package check

import (
	"strconv"
	"strings"

	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/syntax"
	"github.com/comeback-lang/comeback/internal/types"
)

// generics finds the declarations with type parameters. A function with type
// parameters is a template: it is taken out of the declarations that the passes walk,
// and comes back as a function of its own kind (see collect and instance.go). So is a
// method of a type that is declared with type parameters, and a method with type
// parameters of its own. A type with type parameters stays where it is, and is noted
// (see gentype.go), and so does another name for a type, declared with `=`. What the
// checker does not compile answers here: a closed enum written with type parameters, and
// a function with type parameters and no body. Each of those is reported once, where it
// is written, and is then left out as a declaration that could not be parsed is, so that no later pass
// meets it. The list of type parameters is noted either way: the constraints are
// checked, and so are the type arguments that the declaration is given (see
// constraint.go).
func (c *checker) generics() {
	generic := map[string]bool{}
	left := map[string]bool{}
	for f, file := range c.tree.Files {
		pkg := c.filePkg[f]
		root := c.tree.Node(file.Root)
		for i := 0; i < c.tree.ListLen(root.A); i++ {
			index := c.tree.ListAt(root.A, i)
			decl := c.tree.Node(index)
			switch decl.Kind {
			case syntax.NodeTypeDecl:
				for j := 0; j < c.tree.ListLen(decl.A); j++ {
					spec := c.tree.ListAt(decl.A, j)
					s := c.tree.Node(spec)
					if s.Kind != syntax.NodeTypeSpec {
						continue
					}
					c.noteArray(spec)
					if s.C == 0 {
						continue
					}
					key := c.leftKey(pkg, c.tree.Name(s.A))
					list := c.brackets(c.span(s.A).End, s.C, s.Span.End)
					enum := s.B != 0 && c.tree.Node(s.B).Kind == syntax.NodeEnumType
					if !enum {
						generic[key] = true
						c.gTypes[spec] = c.addGeneric("", genericDecl{node: spec, list: s.C, name: c.tree.Name(s.A), isType: true, alias: s.Flag&syntax.FlagAlias != 0}) + 1
						continue
					}
					left[key] = true
					c.leftOut[key] = true
					c.addGeneric(key, genericDecl{node: spec, list: s.C, name: c.tree.Name(s.A), isType: true})
					c.enterFile(int32(f))
					c.report(diag.Diagnostic{
						Code:    diag.BadEnum,
						Message: "the closed enum `" + c.tree.Name(s.A) + "` cannot have type parameters",
						Primary: diag.Label{Span: list, Text: "a closed enum is one type, with the members it lists"},
						Notes:   []string{"the members of a closed enum are constants of one integer type, so there is nothing in it that a type argument could change"},
						Fixes:   []diag.Fix{{Span: list, Replacement: "", Text: "remove the type parameters"}},
					})
					c.leaveOut(spec)
				}
			case syntax.NodeFuncDecl:
				sig := c.tree.Node(decl.B)
				if decl.B == 0 || sig.D == 0 || decl.D != 0 {
					// A method is looked at below, when the types with type
					// parameters are known.
					continue
				}
				name := c.tree.Name(decl.A)
				list := c.brackets(sig.Span.Start, sig.D, sig.Span.End)
				switch {
				case name == "init" || (name == "main" && pkg == c.goal):
					// The functions the program starts in are called by no code that
					// could give them type arguments.
					c.entryLeftOut = c.entryLeftOut || name == "main"
					c.report(diag.Diagnostic{
						Code:    diag.BadEntrySignature,
						Message: "function `" + name + "` takes no type parameters",
						Primary: diag.Label{Span: list, Text: "nothing gives `" + name + "` a type argument"},
						Notes:   []string{"`" + name + "` is called when the program starts, and not by code that could say which types it is for"},
						Fixes:   []diag.Fix{{Span: list, Replacement: "", Text: "remove the type parameters"}},
					})
					c.leaveOut(index)
					continue
				case decl.C == 0 || decl.Flag&syntax.FlagExtern != 0:
					// A function of C, or one without a body: nothing to make
					// instances of.
					c.leftOut[c.leftKey(pkg, name)] = true
					c.gFuncs[index] = c.addGeneric(c.leftKey(pkg, name), genericDecl{node: index, list: sig.D, name: name}) + 1
				default:
					c.gFuncs[index] = c.addGeneric(c.leftKey(pkg, name), genericDecl{node: index, list: sig.D, name: name}) + 1
					c.leaveOut(index)
					continue
				}
				c.notYet(list, "type parameters", []string{"write the function for the concrete types it is used with"})
				c.leaveOut(index)
			}
		}
	}
	// The methods. One of a type with type parameters is a template, and so is one
	// with type parameters of its own. The methods of a type that was left out go
	// with it: the message at the type speaks for them.
	for f, file := range c.tree.Files {
		pkg := c.filePkg[f]
		root := c.tree.Node(file.Root)
		for i := 0; i < c.tree.ListLen(root.A); i++ {
			index := c.tree.ListAt(root.A, i)
			decl := c.tree.Node(index)
			if decl.Kind != syntax.NodeFuncDecl || decl.D == 0 {
				continue
			}
			base := c.tree.Node(decl.D).B
			for step := 0; step < 4 && base != 0; step++ {
				switch n := c.tree.Node(base); n.Kind {
				case syntax.NodeInstance, syntax.NodePointerType, syntax.NodeSharedType, syntax.NodeParen:
					base = n.A
				}
			}
			named := base != 0 && c.tree.Node(base).Kind == syntax.NodeIdent
			if named && left[c.leftKey(pkg, c.tree.Name(base))] {
				c.leaveOut(index)
				continue
			}
			own := decl.B != 0 && c.tree.Node(decl.B).D != 0
			if !own && !(named && generic[c.leftKey(pkg, c.tree.Name(base))]) {
				continue
			}
			name := c.tree.Name(decl.A)
			list := int32(0)
			if own {
				list = c.tree.Node(decl.B).D
			}
			if decl.B != 0 && decl.C != 0 && decl.Flag&syntax.FlagExtern == 0 {
				c.gFuncs[index] = c.addGeneric("", genericDecl{node: index, list: list, name: name, method: true}) + 1
				c.leaveOut(index)
				continue
			}
			// A method without a body: nothing to make instances of.
			c.leftMethods[name] = true
			if own {
				sig := c.tree.Node(decl.B)
				c.addGeneric("", genericDecl{node: index, list: list, name: name})
				c.enterFile(int32(f))
				c.notYet(c.brackets(sig.Span.Start, sig.D, sig.Span.End), "type parameters", []string{"write the method for the concrete types it is used with"})
			}
			c.leaveOut(index)
		}
	}
}

// leaveOut makes a declaration one that the passes skip, as they skip one that the
// parser could not read.
func (c *checker) leaveOut(index int32) {
	n := c.tree.Nodes[index]
	n.Kind = syntax.NodeBad
	c.tree.Nodes[index] = n
}

// brackets returns the span of a list of type parameters with its brackets: from the
// `[` at or after from to the `]` after the last parameter, which stands before limit.
func (c *checker) brackets(from int, list int32, limit int) source.Span {
	start, end := from, from
	for start < limit && c.tree.File.Slice(source.Span{Start: start, End: start + 1}) != "[" {
		start++
	}
	if n := c.tree.ListLen(list); n > 0 {
		end = c.span(c.tree.ListAt(list, n-1)).End
	}
	for end < limit && c.tree.File.Slice(source.Span{Start: end, End: end + 1}) != "]" {
		end++
	}
	return source.Span{Start: start, End: min(end+1, limit)}
}

// leftKey is the key of a declaration in leftOut: its package and its name.
func (c *checker) leftKey(pkg int32, name string) string {
	return strconv.Itoa(int(pkg)) + "." + name
}

// isLeftOut reports whether a name that nothing declares is the name of a function or
// a type with type parameters, of this package or of the function being checked.
func (c *checker) isLeftOut(name string) bool {
	if _, ok := c.localGeneric(name); ok {
		return true
	}
	return c.leftOut[c.leftKey(c.at, name)] || c.leftLocal[name]
}

// namesLeftOut reports whether a node is the name of a function or a type with type
// parameters, which is not compiled yet.
func (c *checker) namesLeftOut(node int32) bool {
	node = c.strip(node)
	if c.tree.Node(node).Kind == syntax.NodeSelector {
		c.qualify(node)
		return c.leftSel[node]
	}
	n := c.tree.Node(node)
	return n.Kind == syntax.NodeIdent && c.lookup(c.tree.Name(node)) == 0 && c.isLeftOut(c.tree.Name(node))
}

// namesType reports whether a node is the name of a type.
func (c *checker) namesType(node int32) bool {
	node = c.strip(node)
	if c.tree.Node(node).Kind != syntax.NodeIdent {
		return false
	}
	obj := c.lookup(c.tree.Name(node))
	return obj != 0 && c.info.Objects[obj].Kind == ObjType
}

// argsNotYet reports the type arguments that a name is given, at their brackets.
func (c *checker) argsNotYet(node int32) {
	n := c.tree.Node(node)
	c.notYet(source.Span{Start: c.span(n.A).End, End: n.Span.End}, "type arguments", []string{})
}

// instanceExpr checks an operand followed by a list in brackets, as in
// `Pair[string, int]`, where an expression is read. The list gives type arguments; a
// value has none, and is indexed by one value.
func (c *checker) instanceExpr(node int32) operand {
	T := &c.info.Types
	n := c.tree.Node(node)
	if _, ok := c.generic(n.A); ok || c.namesLeftOut(n.A) || c.namesGenericType(n.A) {
		t := c.typ(node)
		if t == types.Invalid {
			return invalid()
		}
		return operand{mode: modeType, typ: t}
	}
	if fi, ok := c.genericFunc(n.A); ok {
		args := []int32{}
		for i := 0; i < c.tree.ListLen(n.B); i++ {
			args = append(args, c.tree.ListAt(n.B, i))
		}
		return c.instanceOf(node, fi, args)
	}
	called := toCall(c.usedAs(node))
	if sel := c.strip(n.A); c.tree.Node(sel).Kind == syntax.NodeSelector {
		c.listed, c.listedCalled = sel, called
	}
	x := c.expr(n.A)
	c.listed, c.listedCalled = 0, false
	if x.mode == modeInvalid {
		return invalid()
	}
	if x.mode == modeMethod && c.info.Funcs[c.info.Objects[x.obj].Func].Template() {
		// `m.Convert[int, string]`: a method with type parameters of its own.
		args := []int32{}
		for i := 0; i < c.tree.ListLen(n.B); i++ {
			args = append(args, c.tree.ListAt(n.B, i))
		}
		return c.methodWithList(node, x, args, called)
	}
	if x.mode == modeType {
		c.argsNotYet(node)
		return invalid()
	}
	c.single(&x)
	c.defaultType(&x)
	if x.mode == modeInvalid {
		return invalid()
	}
	count := c.tree.ListLen(n.B)
	for i := 0; i < count; i++ {
		// What the operands use is used, whatever the brackets were meant to be.
		y := c.expr(c.tree.ListAt(n.B, i))
		c.discard(&y)
	}
	first, second, last := c.tree.ListAt(n.B, 0), c.tree.ListAt(n.B, min(1, count-1)), c.tree.ListAt(n.B, count-1)
	d := diag.Diagnostic{
		Code:    diag.InvalidIndex,
		Message: "an index is one value, but " + given(count),
		Primary: diag.Label{Span: source.Span{Start: c.span(second).Start, End: c.span(last).End}, Text: "unexpected"},
		Notes:   []string{"a list in brackets gives type arguments to a function or a type that has type parameters; `" + c.text(n.A) + "` is a value of the type `" + c.typeName(x.typ) + "`"},
	}
	if count == 1 {
		// `xs[i,]`: one value and a comma.
		d.Message = "an index is one value, without a comma"
		d.Primary = diag.Label{Span: source.Span{Start: c.span(first).End, End: n.Span.End - 1}, Text: "unexpected"}
		d.Notes = []string{}
		d.Fixes = []diag.Fix{{Span: d.Primary.Span, Replacement: "", Text: "remove the comma"}}
	}
	if T.Under(x.typ) == types.KindFunc {
		// `double[int, int](2)`: type arguments for a function that takes none.
		list := source.Span{Start: c.span(n.A).End, End: n.Span.End}
		d.Message = "`" + c.text(n.A) + "` takes no type arguments, but " + given(count)
		d.Primary = diag.Label{Span: list, Text: "unexpected"}
		d.Notes = []string{"a list in brackets gives type arguments to a function that has type parameters; `" + c.text(n.A) + "` is a function without them, of the type `" + c.typeName(x.typ) + "`"}
		d.Fixes = []diag.Fix{{Span: list, Replacement: "", Text: "remove the brackets"}}
	}
	if k := T.Under(x.typ); count == 2 && (k == types.KindSlice || k == types.KindArray) {
		switch T.Under(T.Elem(x.typ)) {
		case types.KindSlice, types.KindArray, types.KindString, types.KindMap:
			d.Help = []string{"to reach an element of an element, index twice: `" + c.text(n.A) + "[" + c.text(first) + "][" + c.text(last) + "]`"}
		}
	}
	c.report(d)
	return invalid()
}

// questionOnValue reports a `?` that follows an index of a value inside the brackets
// of another index, as in `xs[ys[i]?]`, or in front of a call, as in `fs[i]?(x)`. The
// parser reads it as an optional type there, because `F[G[int]?]` and `G[int]?(x)` are
// written the same way; here the names are known.
func (c *checker) questionOnValue(node int32) bool {
	n := c.tree.Node(node)
	inner := c.strip(n.A)
	in := c.tree.Node(inner)
	if in.Kind != syntax.NodeIndex && in.Kind != syntax.NodeInstance {
		return false
	}
	if _, ok := c.generic(in.A); ok || c.namesLeftOut(in.A) {
		return false
	}
	if c.namesType(in.A) {
		return false
	}
	x := c.expr(inner)
	c.discard(&x)
	at := source.Span{Start: n.Span.End - 1, End: n.Span.End}
	d := diag.Diagnostic{
		Code:    diag.UnexpectedToken,
		Message: "`?` does not pass an error on in comeback",
		Primary: diag.Label{Span: at, Text: "`?` only makes an optional type, as in `int?`"},
		Notes:   []string{"a value that may be missing, or an error, is handled with `or`: `or return` passes it on to the caller, and `or { ... }` handles it here"},
	}
	rest := c.tree.File.Text[n.Span.End:]
	for len(rest) > 0 && (rest[0] == ' ' || rest[0] == '\t') {
		rest = rest[1:]
	}
	// In front of a call the value would be called, and a function is seldom taken out of
	// where it is: the note has the forms.
	if len(rest) > 0 && (rest[0] == ']' || rest[0] == ',' || rest[0] == ')' && !strings.HasPrefix(rest, ")(")) {
		d.Fixes = []diag.Fix{{Span: at, Replacement: " or return", Text: "write `or return`"}}
	}
	c.report(d)
	return true
}

// noteArray remembers the array type of a declaration `type T[...]E` that is written
// without a space after the name, for listMeant.
func (c *checker) noteArray(spec int32) {
	s := c.tree.Node(spec)
	if s.Kind != syntax.NodeTypeSpec || s.B == 0 || s.C != 0 {
		return
	}
	if t := c.tree.Node(s.B); t.Kind == syntax.NodeArrayType && t.Span.Start == c.span(s.A).End {
		c.afterName[s.B] = spec
	}
}

// listMeant reports `type T[P *C] ...` and `type T[P (C)] ...`, which are arrays of
// length `P * C` and `P(C)` as they are in Go, when `P` is no name that exists and `C`
// may be a type: then a type parameter `P` with the constraint `*C` or `(C)` was meant.
func (c *checker) listMeant(array int32) bool {
	spec, after := c.afterName[array]
	if !after {
		return false
	}
	whole := c.tree.Node(c.tree.Node(array).A)
	// `P *C | *D` is the product `P * C` joined with `*D`.
	length := whole
	for length.Kind == syntax.NodeBinary && length.Op == syntax.Or {
		length = c.tree.Node(length.A)
	}
	name, of := int32(0), int32(0)
	switch {
	case length.Kind == syntax.NodeBinary && length.Op == syntax.Mul:
		name, of = length.A, length.B
	case length.Kind == syntax.NodeCall && c.tree.ListLen(length.B) == 1:
		name, of = length.A, c.tree.ListAt(length.B, 0)
	}
	if name == 0 || c.tree.Node(name).Kind != syntax.NodeIdent || c.lookup(c.tree.Name(name)) != 0 || !c.mayBeType(of) {
		return false
	}
	param := c.tree.Name(name)
	declared := c.tree.Name(c.tree.Node(spec).A)
	constraint := strings.TrimSpace(c.tree.File.Slice(source.Span{Start: c.span(name).End, End: whole.Span.End}))
	c.leftLocal[param] = true
	c.leftOut[c.leftKey(c.at, param)] = true
	c.leftOut[c.leftKey(c.at, declared)] = true
	list := source.Span{Start: c.span(array).Start, End: whole.Span.End + 1}
	c.report(diag.Diagnostic{
		Code:    diag.InvalidArrayLength,
		Message: "`" + c.tree.File.Slice(list) + "` is read as the length of an array, and `" + param + "` is not declared",
		Primary: diag.Label{Span: whole.Span, Text: "read as an expression: the length of an array type"},
		Notes:   []string{"after the name of a type, `[` starts an array type where what follows can be read as an expression; a list of type parameters is told apart by a comma, or by a constraint that no expression can be"},
		Help:    []string{"if `" + param + "` is a type parameter with the constraint `" + constraint + "`, end the list with a comma, or write the constraint as an interface: `type " + declared + "[" + param + " interface{ " + constraint + " }] ...`"},
		Fixes:   []diag.Fix{{Span: source.Span{Start: whole.Span.End, End: whole.Span.End}, Replacement: ",", Text: "add a comma: a list of type parameters"}},
	})
	return true
}

// mayBeType reports whether an expression may be the type of a constraint: it is
// written as a type is, and a name in it is no constant, variable or function.
func (c *checker) mayBeType(node int32) bool {
	node = c.strip(node)
	n := c.tree.Node(node)
	switch n.Kind {
	case syntax.NodeIdent:
		obj := c.lookup(c.tree.Name(node))
		return obj == 0 || c.info.Objects[obj].Kind == ObjType || c.info.Objects[obj].Kind == ObjGeneric
	case syntax.NodeSelector:
		return c.tree.Node(n.A).Kind == syntax.NodeIdent
	case syntax.NodeArrayType, syntax.NodeSliceType, syntax.NodeMapType, syntax.NodeChanType, syntax.NodeStructType, syntax.NodeInterfaceType,
		syntax.NodeFuncType, syntax.NodePointerType, syntax.NodeSharedType, syntax.NodeOptionalType, syntax.NodeInstance, syntax.NodeIndex:
		return true
	case syntax.NodeCall:
		return c.sharedCallee(n.A) && c.tree.ListLen(n.B) == 1 && c.mayBeType(c.tree.ListAt(n.B, 0))
	case syntax.NodeBinary:
		return n.Op == syntax.Mul && c.sharedCallee(n.A) && c.mayBeType(n.B)
	case syntax.NodeUnary:
		return n.Op == syntax.Mul && c.mayBeType(n.A)
	}
	return false
}

// nothingNamed reports the name before a list of type arguments when nothing declares
// it, and says whether it did.
func (c *checker) nothingNamed(node int32) bool {
	node = c.strip(node)
	if c.tree.Node(node).Kind == syntax.NodeSelector {
		// A name that its package does not have was reported where it was looked up.
		c.qualify(node)
		if c.tree.Node(node).Kind == syntax.NodeSelector && !c.refusedName[node] {
			// What is in front of the dot is no package of this file.
			c.typeOf(node)
			return true
		}
		return c.refusedName[node]
	}
	if c.tree.Node(node).Kind != syntax.NodeIdent || c.lookup(c.tree.Name(node)) != 0 || c.isLeftOut(c.tree.Name(node)) {
		return false
	}
	c.undefinedType(node)
	return true
}

// valueBeforeBrace reports a composite literal whose type is written as the index of
// a value, as in `xs[i] { ... }`: outside the header of a statement the parser reads
// the `{` as the start of a literal, as it does after `Vec[int]`.
func (c *checker) valueBeforeBrace(typ int32) bool {
	node := c.strip(typ)
	n := c.tree.Node(node)
	if n.Kind != syntax.NodeIndex && n.Kind != syntax.NodeInstance {
		return false
	}
	if _, ok := c.generic(n.A); ok || c.namesLeftOut(n.A) || c.namesType(n.A) {
		return false
	}
	if base := c.strip(n.A); c.tree.Node(base).Kind == syntax.NodeIdent && c.lookup(c.tree.Name(base)) == 0 {
		return false
	}
	x := c.expr(node)
	if x.mode == modeInvalid || x.mode == modeType {
		return x.mode == modeInvalid
	}
	c.discard(&x)
	c.report(diag.Diagnostic{
		Code:    diag.NotAType,
		Message: "`" + c.text(node) + "` is a value, and the `{` after it starts a composite literal",
		Primary: diag.Label{Span: c.span(node), Text: "a composite literal starts with its type"},
		Notes:   []string{"the block of an `if`, `for` or `switch` follows the header of its statement; after any other operand, `{` starts a literal of the type that is written before it"},
	})
	return true
}
