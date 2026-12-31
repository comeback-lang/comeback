package check

import (
	"strconv"
	"strings"

	"github.com/comeback-lang/comeback/internal/constant"
	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/syntax"
	"github.com/comeback-lang/comeback/internal/types"
)

// ---- Collecting the package level declarations

// collect creates an object for every package level name, before anything is
// resolved, so that declarations may refer to each other in any order, in whichever
// file of the package they are written. The files come in the order of their names.
func (c *checker) collect() []int32 {
	methods := []int32{}
	templates := []int32{}
	order := []int{}
	for _, p := range c.info.Packages {
		order = append(order, p.Files...)
	}
	for _, fi := range order {
		file := c.tree.Files[fi]
		c.enterFile(int32(fi))
		c.current = c.pkg
		root := c.tree.Node(file.Root)
		for i := 0; i < c.tree.ListLen(root.A); i++ {
			index := c.tree.ListAt(root.A, i)
			decl := c.tree.Node(index)
			switch decl.Kind {
			case syntax.NodeConstDecl:
				c.collectConsts(index)
			case syntax.NodeVarDecl:
				for j := 0; j < c.tree.ListLen(decl.A); j++ {
					spec := c.tree.ListAt(decl.A, j)
					names := c.tree.Node(spec).A
					for k := 0; k < c.tree.ListLen(names); k++ {
						ident := c.tree.ListAt(names, k)
						c.declare(c.add(Object{Kind: ObjVar, Name: c.tree.Name(ident), Ident: ident, Func: -1, spec: spec, place: int32(k)}))
					}
					c.info.Globals = append(c.info.Globals, Global{Spec: spec, Index: -1, Pkg: c.at})
				}
			case syntax.NodeTypeDecl:
				for j := 0; j < c.tree.ListLen(decl.A); j++ {
					if spec := c.tree.ListAt(decl.A, j); c.tree.Node(spec).Kind == syntax.NodeTypeSpec {
						c.declareType(spec)
					}
				}
			case syntax.NodeBad:
				// A function with type parameters: a template. It gets its place
				// after every function that is compiled as it is written (see
				// below).
				if g := c.gFuncs[index]; g != 0 && decl.B != 0 && decl.C != 0 && decl.Flag&syntax.FlagExtern == 0 {
					templates = append(templates, index, int32(fi))
				}
			case syntax.NodeFuncDecl:
				ofC := decl.Flag&syntax.FlagExtern != 0
				extern, called := ofC && decl.C == 0, ofC && decl.C != 0
				if ofC && c.externReserved(index) {
					c.importsUsed(decl.B)
					if own := c.tree.Name(decl.A); own != "main" && own != "init" {
						c.leftOut[c.leftKey(c.at, own)] = true // a use of it is no second mistake
					}
					continue
				}
				name := c.tree.Name(decl.A)
				fi := int32(len(c.info.Funcs))
				obj := c.add(Object{Kind: ObjFunc, Name: name, Ident: decl.A, Func: fi})
				f := Func{Decl: index, Object: obj, Name: name, Pkg: c.at, File: c.file, Unsafe: decl.Flag&syntax.FlagUnsafe != 0, Extern: extern, Blocking: decl.Flag&syntax.FlagBlocking != 0, Called: called}
				c.directed(&f, index)
				c.info.Funcs = append(c.info.Funcs, f)
				c.info.Ref[decl.A] = obj
				switch {
				case extern:
					// A function of C: a name of the package like any other.
					c.declare(obj)
				case decl.D != 0:
					methods = append(methods, fi)
				case name == "init":
					// A package may have any number of init functions. They are not names:
					// they run by themselves before main, in the order they are written.
					c.info.Inits = append(c.info.Inits, fi)
					c.calledByItself(fi, "an `init` function", "the `init` functions of a package run by themselves before `main`, in the order they are written")
				default:
					// Execution starts in the `main` of the package that is built, when
					// it is a package main. In any other package, the one built when cb
					// check checks a library included, `main` is a function like the
					// others.
					if c.declare(obj) && name == "main" && c.at == c.goal && c.goalIsMain() {
						c.info.Main = fi
						c.calledByItself(fi, "`main`", "the program starts in `main`, which is called before any of its code has run")
					}
				}
			}
		}
	}
	// The templates: functions with type parameters, whose signature and body are
	// checked as they are written, and for which no code is made. They come after
	// the functions above, which keep the places that the methods in the table of
	// types go by.
	for i := 0; i+1 < len(templates); i += 2 {
		index := templates[i]
		decl := c.tree.Node(index)
		c.enterFile(templates[i+1])
		c.current = c.pkg
		name := c.tree.Name(decl.A)
		fi := int32(len(c.info.Funcs))
		obj := c.add(Object{Kind: ObjFunc, Name: name, Ident: decl.A, Func: fi, Used: true})
		f := Func{Decl: index, Object: obj, Name: name, Pkg: c.at, File: c.file, Unsafe: decl.Flag&syntax.FlagUnsafe != 0, generic: c.gFuncs[index]}
		c.directed(&f, index)
		c.info.Funcs = append(c.info.Funcs, f)
		c.info.Ref[decl.A] = obj
		if decl.D != 0 {
			// A method: of a type with type parameters, or with some of its own.
			methods = append(methods, fi)
			continue
		}
		if c.leftOut[c.leftKey(c.at, name)] {
			// Still reported as a whole (see generics): no use finds it.
			continue
		}
		c.declare(obj)
	}
	if len(order) > 0 {
		c.enterFile(int32(order[len(order)-1]))
		c.current = c.pkg
	}
	c.reservedNames()
	c.declareError()
	return methods
}

// declareType creates the object of a type declaration and puts it into the current
// scope. A declared type is a new named type; an alias is only another name.
func (c *checker) declareType(spec int32) int32 {
	n := c.tree.Node(spec)
	name := c.tree.Name(n.A)
	o := Object{Kind: ObjType, Name: name, Ident: n.A, Func: -1, spec: spec}
	if n.Flag&syntax.FlagAlias == 0 {
		o.Type = c.info.Types.NewNamed(name, spec)
		if written := c.writtenFor(c.at, name); written != name {
			c.info.Types.SetWritten(o.Type, written)
		}
		c.info.Types.SetPackage(o.Type, c.at)
	}
	if g := c.gTypes[spec]; g != 0 {
		// A type with type parameters (see gentype.go).
		o.generic = g
		c.gdecls[g-1].typ = o.Type
	}
	obj := c.add(o)
	c.declare(obj)
	if enum := c.tree.Node(n.B); enum.Kind == syntax.NodeEnumType {
		c.declareMembers(obj, n.B)
	}
	return obj
}

// collectConsts creates the objects of a constant declaration. A line of a group that
// gives no value repeats the type and the values of the line before it.
func (c *checker) collectConsts(decl int32) []int32 {
	objs := []int32{}
	n := c.tree.Node(decl)
	from := int32(0)
	for j := 0; j < c.tree.ListLen(n.A); j++ {
		spec := c.tree.ListAt(n.A, j)
		s := c.tree.Node(spec)
		if c.tree.ListLen(s.C) > 0 || s.B != 0 {
			from = spec
		}
		for k := 0; k < c.tree.ListLen(s.A); k++ {
			ident := c.tree.ListAt(s.A, k)
			obj := c.add(Object{Kind: ObjConst, Name: c.tree.Name(ident), Ident: ident, Func: -1, spec: spec, from: from, place: int32(k), iota: int64(j)})
			objs = append(objs, obj)
			if c.fn == -1 {
				c.declare(obj)
			}
		}
	}
	return objs
}

// collectMethod attaches a method to the type its receiver names.
func (c *checker) collectMethod(fi int32) {
	decl := c.tree.Node(c.info.Funcs[fi].Decl)
	recv := c.tree.Node(decl.D)
	base := recv.B
	for c.tree.Node(base).Kind == syntax.NodeParen {
		base = c.tree.Node(base).A
	}
	// `func (l List[T]) Len() int`: the list names the type parameters of the type.
	whole, listed, with := base, []int32{}, false
	if b := c.tree.Node(base); b.Kind == syntax.NodeInstance || b.Kind == syntax.NodeIndex {
		with = true
		if b.Kind == syntax.NodeInstance {
			for i := 0; i < c.tree.ListLen(b.B); i++ {
				listed = append(listed, c.tree.ListAt(b.B, i))
			}
		} else {
			listed = append(listed, b.B)
		}
		base = b.A
		for c.tree.Node(base).Kind == syntax.NodeParen {
			base = c.tree.Node(base).A
		}
	}
	template := c.info.Funcs[fi].generic != 0
	if template {
		// Whatever is wrong with the receiver, the method is checked no further:
		// its type parameters would have no names.
		c.info.Funcs[fi].dropped = true
	}
	name := c.tree.Name(decl.A)
	if c.cursorReceiver(fi, whole, base, listed) {
		return
	}
	if b := c.tree.Node(base); b.Kind == syntax.NodeSelector && c.tree.Node(b.A).Kind == syntax.NodeIdent {
		if q := c.lookup(c.tree.Name(b.A)); q != 0 && c.info.Objects[q].Kind == ObjPackage {
			c.methodElsewhere(fi, base, q)
			return
		}
	}
	if n := c.tree.Node(base); n.Kind == syntax.NodeSharedType {
		c.leftMethods[name] = true
		c.report(diag.Diagnostic{
			Code:    diag.BadReceiver,
			Message: "a method cannot be declared on `" + c.text(base) + "`",
			Primary: diag.Label{Span: c.span(base), Text: "the methods of the value that is shared are called through it"},
			Help:    []string{"declare the method on the type of the value, `" + c.text(n.A) + "`: it is called on a `" + c.text(base) + "` as it is, where it only reads its receiver"},
		})
		return
	}
	if c.tree.Node(base).Kind != syntax.NodeIdent {
		c.report(diag.Diagnostic{
			Code:    diag.BadReceiver,
			Message: "a method cannot be declared on `" + c.text(base) + "`",
			Primary: diag.Label{Span: c.span(base), Text: "the receiver must be a type declared with a name"},
			Notes:   []string{"a method belongs to a type that the same package declares with `type`"},
			Help:    []string{"declare a type for it, as in `type List " + unmarked(c.text(base)) + "`, and use that as the receiver"},
		})
		return
	}
	typeName := c.tree.Name(base)
	obj, ok := c.scopes[c.pkg].names[typeName]
	if q := c.lookup(typeName); !ok && q != 0 && c.info.Objects[q].Kind == ObjPackage {
		// The name of an import, where a type is expected.
		c.info.Objects[q].Used = true
		c.notAType(base, q)
		return
	}
	if !ok {
		if u, predeclared := c.scopes[c.universe].names[typeName]; predeclared && c.info.Objects[u].Kind == ObjType && c.info.Types.IsConstraintOnly(c.info.Objects[u].Type) {
			c.report(diag.Diagnostic{
				Code:    diag.BadReceiver,
				Message: "a method cannot be declared on the predeclared constraint `" + typeName + "`",
				Primary: diag.Label{Span: c.span(base), Text: "a constraint says which types a type parameter may stand for, and no value has it as its type"},
				Notes:   []string{"a method belongs to a type that the same package declares with `type`"},
				Help:    []string{"write a function with a type parameter that has this constraint, as in `func f[T " + typeName + "](x T)`"},
			})
			return
		}
		if u, predeclared := c.scopes[c.universe].names[typeName]; predeclared && c.info.Objects[u].Kind == ObjType {
			c.report(diag.Diagnostic{
				Code:    diag.BadReceiver,
				Message: "a method cannot be declared on the predeclared type `" + typeName + "`",
				Primary: diag.Label{Span: c.span(base), Text: "`" + typeName + "` is not declared in this package"},
				Notes:   []string{"a method belongs to a type that the same package declares with `type`"},
				Help:    []string{"declare a type for it, as in `type My" + strings.ToUpper(typeName[:1]) + typeName[1:] + " " + typeName + "`, and use that as the receiver"},
			})
			return
		}
		c.undefinedType(base)
		return
	}
	c.info.Ref[base] = obj
	if c.info.Objects[obj].Kind != ObjType {
		c.notAType(base, obj)
		return
	}
	c.resolve(obj)
	named := c.info.Objects[obj].Type
	if named == types.Invalid {
		return
	}
	if o := c.info.Objects[obj]; o.generic != 0 && c.isAlias(obj) {
		c.methodOnGenericAlias(base, obj, name, modeWords(recv.Flag))
		return
	}
	if c.info.Types.Kind(named) != types.KindNamed {
		c.report(diag.Diagnostic{
			Code:    diag.BadReceiver,
			Message: "a method cannot be declared on `" + typeName + "`, which is another name for `" + c.typeName(named) + "`",
			Primary: diag.Label{Span: c.span(base), Text: "this is an alias, not a type of its own"},
			Related: []diag.Label{{Span: c.span(c.info.Objects[obj].Ident), Text: "declared here with `=`"}},
			Notes:   []string{"a method belongs to a type that the same package declares with `type`"},
		})
		return
	}
	if T := &c.info.Types; T.Origin(named) != types.Invalid && !T.IsGeneric(named) {
		// Another name, declared with `=`, for one instance of a type.
		origin := T.Origin(named)
		c.report(diag.Diagnostic{
			Code:    diag.BadReceiver,
			Message: "a method cannot be declared on `" + typeName + "`, which is another name for `" + c.typeName(named) + "`, one instance of `" + T.Name(origin) + "`",
			Primary: diag.Label{Span: c.span(base), Text: "this is an alias of an instance, not a type of its own"},
			Related: []diag.Label{{Span: c.span(c.info.Objects[obj].Ident), Text: "declared here with `=`"}},
			Notes:   []string{"a method of a type with type parameters is declared once, for every instance of the type: no instance has a method that the others lack"},
			Help:    c.methodInstead(origin, name, typeName),
		})
		return
	}
	if pkg := c.info.Types.Package(named); pkg >= 0 && pkg != c.at {
		// Another name, declared with `=`, for a type of another package.
		c.methodThroughAlias(fi, base, obj, named)
		return
	}
	shape := c.shape(named)
	if T := &c.info.Types; T.Kind(shape) == types.KindShared {
		c.report(diag.Diagnostic{
			Code:    diag.BadReceiver,
			Message: "a method cannot be declared on `" + typeName + "`, which is a shared type",
			Primary: diag.Label{Span: c.span(base), Text: "the methods of the value that is shared are called through it"},
			Related: []diag.Label{{Span: c.span(c.info.Objects[obj].Ident), Text: "`" + typeName + "` is declared here"}},
			Help:    []string{"declare the method on `" + c.typeName(T.Elem(shape)) + "`: it is called on " + c.a(named) + " as it is"},
		})
		return
	}
	if T := &c.info.Types; T.Kind(shape) == types.KindPointer {
		d := diag.Diagnostic{
			Code:    diag.BadReceiver,
			Message: "a method cannot be declared on `" + typeName + "`, which is a pointer type",
			Primary: diag.Label{Span: c.span(base), Text: "the methods of what a pointer owns are called through the pointer"},
			Related: []diag.Label{{Span: c.span(c.info.Objects[obj].Ident), Text: "`" + typeName + "` is declared here"}},
			Help:    []string{"declare the method on `" + c.typeName(T.Elem(shape)) + "`: it is called on " + c.a(named) + " as it is"},
		}
		if T.IsParam(T.Elem(shape)) {
			// What the pointer owns is a type parameter, which has no methods of
			// its own to add to.
			list, taken := c.asDeclared(obj, typeName)
			d.Help = []string{"write a function that takes the pointer, as in `func " + name + list + "(x " + taken + ")`"}
		}
		c.report(d)
		return
	}
	if T := &c.info.Types; T.IsConstraintOnly(shape) {
		c.report(diag.Diagnostic{
			Code:    diag.BadReceiver,
			Message: "a method cannot be declared on `" + typeName + "`, which is a constraint",
			Primary: diag.Label{Span: c.span(base), Text: "a constraint says which types a type parameter may stand for, and no value has it as its type"},
			Related: []diag.Label{{Span: c.span(c.info.Objects[obj].Ident), Text: "`" + typeName + "` is declared here"}},
			Help:    []string{"write a function with a type parameter that has this constraint, as in `func " + name + "[T " + typeName + "](x T)`"},
		})
		return
	}
	if T := &c.info.Types; T.Kind(shape) == types.KindInterface {
		d := diag.Diagnostic{
			Code:    diag.BadReceiver,
			Message: "a method cannot be declared on `" + typeName + "`, which is an interface",
			Primary: diag.Label{Span: c.span(base), Text: "an interface lists the methods of other types and has none of its own"},
			Related: []diag.Label{{Span: c.span(c.info.Objects[obj].Ident), Text: "`" + typeName + "` is declared here"}},
			Help:    []string{"write a function that takes " + c.a(named) + ", as in `func " + name + "(x " + typeName + ")`"},
		}
		if list, taken := c.asDeclared(obj, typeName); list != "" {
			d.Help = []string{"write a function that takes " + article(taken) + ", as in `func " + name + list + "(x " + taken + ")`"}
		}
		if T.IsUnion(shape) {
			d.Message = "a method cannot be declared on `" + typeName + "`, which is a union"
			d.Primary.Text = "a union has the methods that its declaration lists, and each member implements them"
			d.Help = []string{
				"to call `" + name + "` on " + c.a(named) + ", list it in the declaration of `" + typeName + "` and declare it on every member: " + c.members(shape),
				"or write a function that takes " + c.a(named) + " and switches on the type it holds",
			}
		}
		c.report(d)
		return
	}
	if !c.receiverList(fi, obj, base, with, whole, listed) {
		return
	}
	own := c.ownTypeParams(fi)
	if name == types.Cleanup && own > 0 {
		sig := c.tree.Node(decl.B)
		list := c.brackets(sig.Span.Start, sig.D, sig.Span.End)
		c.report(diag.Diagnostic{
			Code:    diag.BadCleanup,
			Message: "the cleanup method of `" + typeName + "` cannot have type parameters of its own",
			Primary: diag.Label{Span: list, Text: "nothing gives these a type argument"},
			Notes:   []string{"the compiler calls `cleanup` when the owner of " + article(typeName) + " dies, and it has no type argument to give"},
			Fixes:   []diag.Fix{{Span: list, Replacement: "", Text: "remove the type parameters"}},
		})
		return
	}
	if name == types.Cleanup && !c.info.Types.IsView(named) && !c.cleanupDecl(c.info.Funcs[fi].Decl, typeName) {
		return
	}
	c.info.Funcs[fi].dropped = false
	if name == types.Cleanup {
		c.calledByItself(fi, "the cleanup method of `"+typeName+"`", "the compiler calls `cleanup` by itself when the owner of "+article(typeName)+" dies")
	}
	f := c.info.Funcs[fi]
	f.Method = true
	f.RecvType = named
	c.info.Funcs[fi] = f
	c.info.Objects[f.Object].Name = typeName + "." + name
	for _, m := range c.info.Types.Methods(named) {
		if m.Name == name {
			d := diag.Diagnostic{
				Code:    diag.Redeclared,
				Message: "method `" + typeName + "." + name + "` is declared twice",
				Primary: diag.Label{Span: c.span(decl.A), Text: "declared again here"},
				Related: []diag.Label{{Span: c.span(c.tree.Node(c.info.Funcs[m.Func].Decl).A), Text: "first declared here"}},
				Notes:   []string{"a type can have only one method of each name"},
				Help:    []string{"remove one of the two declarations, or give one a different name"},
			}
			c.report(d)
			return
		}
	}
	mode := types.ModeDefault
	switch {
	case recv.Flag&syntax.FlagInout != 0:
		mode = types.ModeInout
	case recv.Flag&syntax.FlagSink != 0:
		mode = types.ModeSink
	}
	c.info.Types.AddMethod(named, types.Method{Name: name, Mode: mode, Whole: mode == types.ModeInout && recv.Flag&syntax.FlagVar != 0, Unsafe: c.info.Funcs[fi].Unsafe, Func: fi, Generic: template, Own: own})
}

func (c *checker) notAType(node int32, obj int32) {
	o := c.info.Objects[obj]
	o.Name = c.asWritten(obj)
	d := diag.Diagnostic{
		Code:    diag.NotAType,
		Message: "`" + o.Name + "` is not a type",
		Primary: diag.Label{Span: c.span(node), Text: "a type is expected here, and `" + o.Name + "` is a " + c.what(obj)},
	}
	if o.Ident != 0 {
		d.Related = []diag.Label{{Span: c.span(o.Ident), Text: "`" + o.Name + "` is declared here"}}
	}
	if u, predeclared := c.scopes[c.universe].names[o.Name]; o.Kind == ObjPackage && predeclared && c.info.Objects[u].Kind == ObjType {
		// An import that hides a type every file has.
		d.Related = []diag.Label{{Span: c.span(o.Ident), Text: "this import is known as `" + o.Name + "`, which hides the predeclared type `" + o.Name + "` in this file"}}
		d.Help = []string{"give the import another name in this file, as in `import " + o.Name + "s ...`, and `" + o.Name + "` is the type again"}
	}
	c.report(d)
}

// ---- Resolving declarations

// saved is the part of the checker's state that belongs to the declaration being
// checked. Resolving another declaration on demand must not disturb it.
type saved struct {
	file     int32
	current  int32
	fn       int32
	iota     int64
	iotaOK   bool
	indirect int
	depends  int32
	// The `unsafe` block around the place that needed the declaration, the statement
	// it stands in, and whether it is the operand of `unsafe.Sizeof`: none of them
	// holds for the declaration that is looked at meanwhile.
	block       int32
	crossed     bool
	inStmt      int32
	inHeader    int32
	unevaluated bool
	// The aliases that are being read: another declaration ends the chain of them.
	inPlaceOf int32
	reading   []int32
	readFrom  int
}

// enterPackage leaves the declaration being checked for a package level declaration
// that it needs: the names of that one are looked up from its own file.
func (c *checker) enterPackage(decl int32) saved {
	s := saved{file: c.file, current: c.current, fn: c.fn, iota: c.iota, iotaOK: c.iotaOK, indirect: c.indirect, depends: c.depends, block: c.block, crossed: c.crossed, inStmt: c.inStmt, inHeader: c.inHeader, unevaluated: c.unevaluated, inPlaceOf: c.inPlaceOf, reading: c.reading, readFrom: c.readFrom}
	c.enterFile(c.fileOf(decl))
	c.current, c.fn, c.iotaOK, c.indirect, c.depends = c.home(), -1, false, 0, 0
	c.block, c.crossed, c.inStmt, c.inHeader, c.unevaluated, c.inPlaceOf = 0, false, 0, 0, false, 0
	c.reading, c.readFrom = []int32{}, 0
	return s
}

func (c *checker) leave(s saved) {
	c.enterFile(s.file)
	c.current, c.fn, c.iota, c.iotaOK, c.indirect, c.depends = s.current, s.fn, s.iota, s.iotaOK, s.indirect, s.depends
	c.block, c.crossed, c.inStmt, c.inHeader, c.unevaluated, c.inPlaceOf = s.block, s.crossed, s.inStmt, s.inHeader, s.unevaluated, s.inPlaceOf
	c.reading, c.readFrom = s.reading, s.readFrom
}

// resolve makes sure a package level object has its type, and a constant its value.
func (c *checker) resolve(obj int32) {
	o := c.info.Objects[obj]
	if o.state != unresolved || o.Ident == 0 {
		return
	}
	switch o.Kind {
	case ObjType:
		if o.generic != 0 && c.gdecls[o.generic-1].state == resolving {
			// Asked for by what its own list of type parameters names: it is read once the
			// list is, and is not known here.
			return
		}
		s := c.enterPackage(o.Ident)
		if c.isAlias(obj) {
			c.reading, c.readFrom = s.reading, s.readFrom
		}
		c.resolveType(obj)
		c.leave(s)
	case ObjConst:
		s := c.enterPackage(o.Ident)
		c.resolveConst(obj)
		c.leave(s)
	case ObjVar:
		if o.Func == -1 {
			s := c.enterPackage(o.Ident)
			c.resolveVarSpec(o.spec)
			c.leave(s)
		}
	case ObjFunc:
		if c.info.Funcs[o.Func].dropped {
			c.info.Objects[obj].state = resolved
			return
		}
		s := c.enterPackage(o.Ident)
		opened := c.openTypeParams(o.Func)
		c.signature(o.Func)
		if opened {
			c.closeTypeParams()
		}
		c.leave(s)
	}
}

// resolveAll resolves every package level declaration, then checks what can only be
// checked once all types are known.
func (c *checker) resolveAll() {
	last := int32(len(c.info.Objects))
	// Types first: what follows looks inside them.
	for obj := int32(1); obj < last; obj++ {
		if o := c.info.Objects[obj]; o.Ident != 0 && o.Kind == ObjType {
			c.resolve(obj)
		}
	}
	c.readAgain()
	c.tellEndless()
	c.info.Types.Release()
	for obj := int32(1); obj < last; obj++ {
		c.holdsItself(obj, true)
	}
	for obj := int32(1); obj < last; obj++ {
		c.holdsItself(obj, false)
	}
	c.neverKnown()
	c.emptyCircles()
	c.info.Types.Declared()
	c.tellTooLarge()
	if c.refusedOne {
		c.refuseUsers()
	}
	c.typesDone = true
	for _, k := range c.keysWait {
		c.enterFile(k.file)
		c.mapKey(k.node, k.key)
	}
	for _, r := range c.resultsWait {
		c.enterFile(r.file)
		T, whole := &c.info.Types, r.value
		if !r.whole {
			whole = T.Tuple([]types.Type{})
		}
		switch {
		case r.whole && c.distinctNow(r.value, r.err, r.valueNode, r.errNode):
		case !r.whole && c.errorHandledNow(r.err, r.errNode):
		default:
			c.indistinct[T.Result(whole, r.err)] = true
		}
	}
	c.composedLater()
	c.codeAsked()
	for obj := int32(1); obj < last; obj++ {
		if o := c.info.Objects[obj]; o.Ident != 0 && (o.Kind != ObjVar || o.Func == -1) {
			c.resolve(obj)
		}
	}
	c.declsDone = true
	c.clausesKnown()
	c.tellHeldBack()
	c.allTypeParams()
	c.checkArgsLater()
	c.checkValueUses()
	// A struct type cannot have a field and a method of one name.
	for obj := int32(1); obj < last; obj++ {
		o := c.info.Objects[obj]
		if o.Kind != ObjType || o.Ident == 0 || o.Type == types.Invalid || c.info.Types.Kind(o.Type) != types.KindNamed {
			continue
		}
		c.from(o.Ident)
		for _, m := range c.info.Types.Methods(o.Type) {
			if m.One {
				continue // a method of a cursor: see cursorMethodNames
			}
			for i := 0; i < c.info.Types.NumFields(o.Type); i++ {
				if f := c.info.Types.Field(o.Type, i); f.Name != m.Name || c.hidden(f.Name, f.Pkg) {
					continue // a field that another package does not export is no name here
				}
				c.report(diag.Diagnostic{
					Code:    diag.Redeclared,
					Message: "type `" + o.Name + "` has a field and a method that are both named `" + m.Name + "`",
					Primary: diag.Label{Span: c.span(c.tree.Node(c.info.Funcs[m.Func].Decl).A), Text: "the method is declared here"},
					Related: []diag.Label{{Span: c.span(o.Ident), Text: "the type has a field `" + m.Name + "`"}},
					Notes:   []string{"`x." + m.Name + "` could mean either, so a type cannot have both"},
					Help:    []string{"give the field or the method a different name"},
				})
			}
		}
	}
	c.viewsAtTop(last)
	c.entryPoints()
}

// methodInstead says what is written in place of a method on an alias of an instance of origin:
// a method of the type, where this package declares that, and otherwise a function.
func (c *checker) methodInstead(origin types.Type, name string, alias string) []string {
	function := "write a function that takes " + article(alias) + ", as in `func " + name + "(x " + alias + ")`"
	if c.info.Types.Package(origin) != c.at {
		return []string{function}
	}
	return []string{"declare it on the type, as in `func (x " + c.typeName(origin) + ") " + name + "()`, if every instance can have it", "or " + function}
}

// entryPoints checks main and the init functions.
func (c *checker) entryPoints() {
	check := func(fi int32) {
		f := c.info.Funcs[fi]
		c.from(f.Decl)
		decl := c.tree.Node(f.Decl)
		if f.Fails && (f.Name == "init" || (f.Err != types.Invalid && f.Err != c.info.Error)) {
			// An error that leaves `main` is written with its method `Error`, which the
			// interface `error` promises.
			at := c.tree.Node(decl.B).C
			d := diag.Diagnostic{
				Code:    diag.BadEntrySignature,
				Message: "function `main` can fail only with an `error`, and this is " + c.a(f.Err),
				Primary: diag.Label{Span: c.span(at), Text: "not `error`"},
				Notes:   []string{"an error that reaches the end of `main` is written to standard error as `error: ...`, and the program exits with status 1"},
				Help:    []string{"declare it as `func main() ! error`, or handle the error in `main`"},
			}
			if f.Name == "main" && c.flaw(f.Err, c.info.Error).Kind == types.NoFlaw {
				// Every error the body returns is still one after the change.
				d.Help = []string{}
				d.Fixes = []diag.Fix{{Span: c.span(at), Replacement: "error", Text: c.a(f.Err) + " is an `error`: declare `main` with that type"}}
			}
			if f.Name == "init" {
				d.Message = "function `init` cannot return an error"
				d.Primary.Text = "`init` is called by the program's start, which has nowhere to pass an error on to"
				d.Notes = []string{}
				d.Help = []string{"handle the error in `init`, with `or { ... }`"}
			}
			c.report(d)
		}
		if len(f.Params) == 0 && len(f.Results) == 0 {
			return
		}
		what := "parameters"
		if len(f.Params) == 0 {
			what = "results"
		}
		c.report(diag.Diagnostic{
			Code:    diag.BadEntrySignature,
			Message: "function `" + f.Name + "` cannot have " + what,
			Primary: diag.Label{Span: c.span(decl.B), Text: "`" + f.Name + "` is declared as `func " + f.Name + "()`"},
			Notes:   []string{"`main` and `init` are called by the program's start, which passes nothing and expects nothing back"},
		})
	}
	for _, fi := range c.info.Inits {
		check(fi)
	}
	if c.info.Main >= 0 {
		check(c.info.Main)
		return
	}
	clause := c.clause(c.goal)
	if clause == 0 || c.tree.Name(clause) != "main" || c.entryLeftOut {
		return
	}
	d := diag.Diagnostic{
		Code:    diag.MissingMain,
		Message: "the program has no function `main`",
		Primary: diag.Label{Span: c.span(clause), Text: "`package main` is a program, and a program starts in `main`"},
		Help:    []string{"declare it: `func main() {}`"},
	}
	if obj, ok := c.scopes[c.pkgScopes[c.goal]].names["main"]; ok && c.info.Objects[obj].Kind != ObjFunc {
		d.Related = []diag.Label{{Span: c.span(c.info.Objects[obj].Ident), Text: "this `main` is a " + c.what(obj) + ", not a function"}}
	}
	c.report(d)
}

// resolveType finds the underlying type of a declared type.
func (c *checker) resolveType(obj int32) {
	c.info.Objects[obj].state = resolving
	spec := c.tree.Node(c.info.Objects[obj].spec)
	if c.depth < len(c.opened) {
		c.opened[c.depth] = obj
	} else {
		c.opened = append(c.opened, obj)
	}
	c.depth++
	if c.tree.Node(spec.B).Kind == syntax.NodeEnumType {
		c.resolveEnum(obj)
		c.depth--
		return
	}
	alias := spec.Flag&syntax.FlagAlias != 0
	outer := c.doubt
	c.doubt = false
	reading, readFrom := c.reading, c.readFrom
	c.reading = []int32{}
	if alias {
		c.reading = append(c.reading, obj)
		c.reading = append(c.reading, reading...)
	}
	// What a type with type parameters is declared as is read with them in scope.
	generic := c.info.Objects[obj].generic
	if generic != 0 {
		c.typeParams(generic - 1)
		c.openParams(generic - 1)
	}
	if alias && generic != 0 {
		// It holds nothing in place: each use reads what it stands for where the use
		// is written (see aliasInPlace).
		c.indirect, c.readFrom = 1, 1
	}
	if alias {
		c.behind = spec.B
	}
	under := c.constraintExpr(spec.B)
	if generic != 0 {
		c.close()
	}
	if o := c.info.Objects[obj]; o.Name == "Ref" && under != types.Invalid && c.info.Packages[o.Pkg].Held && c.info.Packages[o.Pkg].Path == "arena" {
		// The number in a Ref is never 0, which leaves 0 for the none of a Ref[T]?.
		under = c.info.Types.Filled(under)
	}
	if !alias && under != types.Invalid && c.unseen(c.info.Objects[obj].Type) != "" {
		// What C has in it beside the fields would be left out of a comparison.
		under = c.info.Types.Partial(under)
	}
	c.reading, c.readFrom = reading, readFrom
	c.depth--
	doubt := c.doubt
	c.doubt = outer
	if doubt {
		c.draft(obj, under)
		return
	}
	o := c.info.Objects[obj]
	switch {
	case under == types.Invalid:
		o.Type = types.Invalid
	case alias && generic != 0 && c.info.Types.IsParam(under):
		c.declaredAsParam(obj, spec.B, under)
		o.Type = types.Invalid
	case alias && c.info.Types.Parts(under) > types.MaxParts:
		c.aliasTooLarge(obj, under)
		o.Type = types.Invalid
	case alias:
		o.Type = under
	case c.isEnum(under):
		c.overEnum(o, spec.B, under)
		o.Type = types.Invalid
	case generic != 0 && c.info.Types.IsParam(under):
		c.declaredAsParam(obj, spec.B, under)
		c.info.Types.SetUnderlying(o.Type, c.info.Types.Struct([]types.Field{}))
		o.Type = types.Invalid
	default:
		c.info.Types.SetOfC(o.Type, c.info.Types.OfC(under))
		c.info.Types.SetUnderlying(o.Type, under)
		c.namedAs[spec.B] = o.Type
		c.declaredOver[obj] = under
		if c.methodsKnown {
			c.overCleanup(obj)
		} else {
			c.overWaits = append(c.overWaits, obj)
		}
	}
	c.refusedOne = c.refusedOne || o.Type == types.Invalid
	o.state = resolved
	c.info.Objects[obj] = o
	c.info.TypeOf[spec.A] = o.Type
}

// overCleanup reports a type that is declared over a type with a cleanup method. A
// declared type has none of the methods of the type under it, so its values would hold
// what the other type releases and never release it. The declaration stands as it is
// written, so that nothing else is reported on its uses.
func (c *checker) overCleanup(obj int32) {
	T := &c.info.Types
	over := c.declaredOver[obj]
	if over == types.Invalid || T.Kind(over) != types.KindNamed || !T.HasCleanup(over) {
		return
	}
	o := c.info.Objects[obj]
	spec := c.tree.Node(o.spec)
	file := c.file
	c.from(spec.B)
	list, _ := c.asDeclared(obj, o.Name)
	written := c.tree.File.Slice(c.span(spec.B))
	d := diag.Diagnostic{
		Code:    diag.OverCleanupType,
		Message: "`" + o.Name + "` is declared over `" + c.typeName(over) + "`, which has a cleanup method",
		Primary: diag.Label{Span: c.span(spec.B), Text: "`" + o.Name + "` would hold what " + article(c.typeName(over)) + " holds, without its cleanup method"},
		Notes:   []string{"a type that is declared over another has what that type is declared as and none of its methods, the cleanup method included: nothing would release what a value of `" + o.Name + "` holds when it dies"},
		Help:    []string{"to keep the cleanup method, embed the type: `type " + o.Name + list + " struct { " + written + " }`"},
	}
	d.Help = append(d.Help, "to give `"+c.typeName(over)+"` a second name, declare an alias: `type "+o.Name+list+" = "+written+"`")
	if sel := T.Lookup(over, types.Cleanup); sel.Kind == types.MethodSel && sel.Method.Func >= 0 && int(sel.Method.Func) < len(c.info.Funcs) {
		if decl := c.info.Funcs[sel.Method.Func].Decl; decl != 0 {
			d.Related = []diag.Label{{Span: c.span(c.tree.Node(decl).A), Text: "the cleanup method of `" + c.typeName(over) + "` is declared here"}}
		}
	}
	c.report(d)
	c.enterFile(file)
}

// recursive reports a type that contains itself.
func (c *checker) recursive(use int32, obj int32) {
	if c.inPlaceOf != 0 {
		c.recursiveByAlias(obj)
		return
	}
	o := c.info.Objects[obj]
	if _, enum := c.enums[obj]; enum && c.tree.Node(c.tree.Node(o.spec).B).A != use && c.bases[obj] != types.Invalid {
		// A closed enum that is named in the value of one of its own members, as the
		// type of a value. It holds nothing of itself: it is only not complete yet.
		c.selfReference(use, obj)
		return
	}
	// The use is the integer type under an enum: `type Loop enum Loop`, or two enums
	// that are each declared over the other.
	for _, enum := range c.enumObjects() {
		eo := c.info.Objects[enum]
		if c.tree.Node(c.tree.Node(eo.spec).B).A != use {
			continue
		}
		d := diag.Diagnostic{
			Code:    diag.BadEnum,
			Message: "`" + eo.Name + "` is declared as an enum of itself",
			Primary: diag.Label{Span: c.span(use), Text: "expected an integer type"},
			Notes:   []string{"the members of a closed enum are stored as the integer type that follows `enum`, and as an `int` when none is written"},
			Help:    []string{"write an integer type, as in `enum uint8 { ... }`, or leave the type out"},
		}
		if enum != obj {
			d.Message = "`" + eo.Name + "` is declared as an enum of `" + o.Name + "`, which is declared in terms of `" + eo.Name + "`"
			d.Related = []diag.Label{{Span: c.span(o.Ident), Text: "`" + o.Name + "` is declared here"}}
		}
		c.report(d)
		return
	}
	if _, enum := c.enums[obj]; enum && c.basing[obj] {
		// The integer type under the enum is another name of the enum, or is built
		// from it: `type A enum B { X }` beside `type B = A`.
		at := c.tree.Node(c.tree.Node(o.spec).B).A
		c.report(diag.Diagnostic{
			Code:    diag.BadEnum,
			Message: "`" + o.Name + "` is declared as an enum of `" + c.text(at) + "`, which is declared in terms of `" + o.Name + "`",
			Primary: diag.Label{Span: c.span(at), Text: "expected an integer type"},
			Related: []diag.Label{{Span: c.span(use), Text: "`" + o.Name + "` is used here"}},
			Notes:   []string{"the members of a closed enum are stored as the integer type that follows `enum`, and as an `int` when none is written"},
			Help:    []string{"write an integer type, as in `enum uint8 { ... }`, or leave the type out"},
		})
		return
	}
	// The circle goes through the value of a member of a closed enum: a type that
	// needs the enum is used in that value. Nothing holds itself there; the enum is
	// only not complete yet, whichever of the two declarations comes first.
	for i := c.depth - 1; i >= 0 && c.opened[i] != obj; i-- {
		if _, enum := c.enums[c.opened[i]]; !enum || c.basing[c.opened[i]] {
			continue
		}
		c.enumNotComplete(use, c.opened[i], "`"+o.Name+"` is used here, and its declaration needs `"+c.info.Objects[c.opened[i]].Name+"`", "")
		return
	}
	if c.isAlias(obj) {
		c.aliasOfItself(use, obj)
		return
	}
	c.report(diag.Diagnostic{
		Code:    diag.RecursiveType,
		Message: "type `" + o.Name + "` contains itself",
		Primary: diag.Label{Span: c.span(use), Text: article(o.Name) + " would hold another `" + o.Name + "` here, without end"},
		Related: []diag.Label{{Span: c.span(o.Ident), Text: "`" + o.Name + "` is declared here"}},
		Notes:   []string{"a struct, an array, an optional and a union hold their parts in place, so a type cannot be a part of itself"},
		Help:    []string{"a slice can refer to the type it is part of, as in `[]" + o.Name + "`"},
	})
}

// resolveConst computes the type and value of a constant.
func (c *checker) resolveConst(obj int32) {
	o := c.info.Objects[obj]
	if o.member != 0 && c.info.Objects[o.member-1].state == unresolved {
		// A member is never resolved ahead of its enum. A declaration above the enum
		// that names the member comes here first; were the member computed now, the
		// enum would find it half done when a line of its body names it, and would
		// close its list of members without it. The enum resolves every member in the
		// order they are written, this one among them.
		c.resolve(o.member - 1)
		if c.info.Objects[obj].state != unresolved {
			return
		}
		o = c.info.Objects[obj]
	}
	o.state = resolving
	c.info.Objects[obj] = o
	typ, val := c.constValue(obj)
	if c.countCycle == obj {
		// Nothing that names a member said where the circle closes.
		c.countCycle = 0
		c.selfReference(o.Ident, obj)
		typ = types.Invalid
	}
	o = c.info.Objects[obj]
	o.Type, o.Value, o.state = typ, val, resolved
	c.info.Objects[obj] = o
	c.info.TypeOf[o.Ident] = typ
	c.info.ValueOf[o.Ident] = val
}

func (c *checker) constValue(obj int32) (types.Type, constant.Value) {
	o := c.info.Objects[obj]
	if o.member != 0 {
		return c.memberValue(obj)
	}
	names := c.tree.Node(o.spec).A
	if o.from == 0 || c.tree.ListLen(c.tree.Node(o.from).C) == 0 {
		c.report(diag.Diagnostic{
			Code:    diag.AssignmentCount,
			Message: "constant `" + o.Name + "` is declared without a value",
			Primary: diag.Label{Span: c.span(o.Ident), Text: "expected `=` and a value after this"},
			Notes:   []string{"only a line of a `const ( ... )` group may leave its value out, and it then repeats the line before it"},
		})
		return types.Invalid, constant.Value{}
	}
	from := c.tree.Node(o.from)
	count := int32(c.tree.ListLen(from.C))
	if count != int32(c.tree.ListLen(names)) {
		if o.place == 0 {
			c.countMismatch(names, from.C, "constant", o.spec != o.from)
		}
		return types.Invalid, constant.Value{}
	}
	c.iota, c.iotaOK = o.iota, true
	value := c.tree.ListAt(from.C, int(o.place))
	x := c.expr(value)
	c.iotaOK = false
	declared := types.Invalid
	if from.B != 0 {
		declared = c.typ(from.B)
		if declared == types.Invalid {
			return types.Invalid, constant.Value{}
		}
		if c.info.Types.IsParam(declared) {
			d := diag.Diagnostic{
				Code:    diag.NotConstant,
				Message: "a constant cannot have the type `" + c.typeName(declared) + "`, which is a type parameter",
				Primary: diag.Label{Span: c.span(from.B), Text: "this type is known for each use of the function"},
				Notes:   []string{"the value of a constant is known when the program is compiled, and a value of a type parameter is made when the program runs, for the type that stands for it"},
				Help:    []string{"declare it with `var` instead, or leave the type out: a constant without a type fits every type that can hold it"},
			}
			if label, ok := c.declaredParam(declared); ok {
				d.Related = append(d.Related, label)
			}
			c.report(d)
			return types.Invalid, constant.Value{}
		}
		if c.info.Packages[c.at].Header != "" && c.info.Types.IsRaw(declared) && x.mode == modeConst {
			// An address, which clang computed out of a macro.
			return declared, x.val
		}
		if !c.info.Types.IsBasic(declared) && !c.isEnum(declared) {
			c.report(diag.Diagnostic{
				Code:    diag.NotConstant,
				Message: "a constant cannot have the type `" + c.typeName(declared) + "`",
				Primary: diag.Label{Span: c.span(from.B), Text: "constants are numbers, strings and booleans"},
				Help:    []string{"declare it with `var` instead"},
			})
			return types.Invalid, constant.Value{}
		}
	}
	if x.mode == modeInvalid {
		return types.Invalid, constant.Value{}
	}
	if x.mode != modeConst {
		c.single(&x)
		if x.mode != modeInvalid {
			d := diag.Diagnostic{
				Code:    diag.NotConstant,
				Message: "the value of constant `" + o.Name + "` is not constant",
				Primary: diag.Label{Span: c.span(value), Text: "this is computed when the program runs"},
				Notes:   []string{"the value of a constant is known when the program is compiled: it is built from literals, other constants and operators"},
				Help:    []string{"declare `" + o.Name + "` with `var` instead of `const`"},
			}
			c.unsizedIn(&d, value)
			if c.address(value) != 0 {
				d.Message = "`" + o.Name + "` cannot be a constant: `" + c.text(value) + "` is an address"
				d.Primary.Text = "a macro of the header stands for this address, of the type `" + c.typeName(x.typ) + "`"
				d.Notes = []string{"the constants that a program declares are numbers, strings and booleans"}
			}
			if len(d.Notes) > 1 {
				d.Help = []string{"declare `" + o.Name + "` with `var` instead of `const`: a variable holds what is computed when the program runs"}
			}
			c.report(d)
		}
		return types.Invalid, constant.Value{}
	}
	if declared != types.Invalid {
		c.assign(&x, declared, "constant `"+o.Name+"`", from.B)
		if x.mode == modeInvalid {
			return types.Invalid, constant.Value{}
		}
	}
	if c.info.Types.HasCleanup(x.typ) {
		c.constantWithCleanup(o, from, value, x.typ)
		return types.Invalid, constant.Value{}
	}
	return x.typ, x.val
}

// constantWithCleanup reports a constant of a type with a cleanup method (ruling of
// 2026-12-13): every use of a constant makes a value of its type, so the method would
// run once for every place that names it. A line of a group that repeats the line above
// is said with that line.
func (c *checker) constantWithCleanup(o Object, from syntax.Node, value int32, t types.Type) {
	if o.spec != o.from || o.place != 0 {
		return
	}
	name := c.typeName(t)
	primary := diag.Label{Span: c.span(value), Text: "this is a value of `" + name + "`"}
	if from.B != 0 {
		primary = diag.Label{Span: c.span(from.B), Text: "`" + name + "` has a cleanup method"}
	}
	d := diag.Diagnostic{
		Code:    diag.ConstantWithCleanup,
		Message: "constant `" + o.Name + "` cannot have the type `" + name + "`, which has a cleanup method",
		Primary: primary,
		Notes: []string{
			"every use of a constant makes a new value of its type, and the cleanup method of each runs where it dies: `" + o.Name + "` would release what it stands for once for every place that names it",
		},
		Help: []string{
			"to name a value that the package makes, declare a function that makes it: `func " + o.Name + "() " + name + " { return ... }`",
		},
	}
	names := c.tree.Node(o.spec).A
	if c.fn != -1 {
		// A constant of a function: a variable holds one value, which is cleaned up
		// once, where the block ends. A variable of such a type is used by its
		// declaration, so the fix leaves no unused variable behind.
		text := "to hold one value of `" + name + "`, declare a variable in its place: `var` in place of `const` makes one value, and its cleanup method runs once, where the block ends"
		d.Help = []string{}
		if at, ok := c.constKeyword(o.spec); ok && c.tree.ListLen(names) == 1 && !strings.Contains(c.tree.Text(value), "iota") {
			d.Fixes = []diag.Fix{{Span: at, Replacement: "var", Text: text}}
		} else {
			d.Help = []string{text}
		}
	}
	switch v := c.tree.Node(c.strip(value)); {
	case from.B != 0:
		// The type is left out: the constant is untyped, and a value of the type is
		// made where the constant is given it.
		at := source.Span{Start: c.span(c.tree.ListAt(names, c.tree.ListLen(names)-1)).End, End: c.span(from.B).End}
		d.Fixes = append(d.Fixes, diag.Fix{Span: at, Replacement: "", Text: "or, to name only the value, leave the type out: an untyped constant becomes a `" + name + "` where it is given that type", Choice: true})
	case v.Kind == syntax.NodeCall && c.tree.ListLen(v.B) == 1 && c.tree.ListLen(names) == 1:
		arg := c.tree.ListAt(v.B, 0)
		d.Fixes = append(d.Fixes, diag.Fix{Span: c.span(value), Replacement: c.text(arg), Text: "or, to name only the value, leave the conversion out: an untyped constant becomes a `" + name + "` where it is given that type", Choice: true})
	}
	if sel := c.info.Types.Lookup(t, types.Cleanup); sel.Kind == types.MethodSel {
		if decl := c.info.Funcs[sel.Method.Func].Decl; decl != 0 {
			d.Related = []diag.Label{{Span: c.span(c.tree.Node(decl).A), Text: "the cleanup method of `" + name + "` is declared here"}}
		}
	}
	c.report(d)
}

// constKeyword returns where the keyword `const` stands before a line of a declaration
// of constants, when the declaration has that one line: a line of a group has a
// parenthesis before it.
func (c *checker) constKeyword(spec int32) (source.Span, bool) {
	text := c.tree.File.Text
	at := c.span(spec).Start
	for at > 0 && (text[at-1] == ' ' || text[at-1] == '\t') {
		at--
	}
	if at < len("const") || text[at-len("const"):at] != "const" {
		return source.Span{}, false
	}
	if before := at - len("const"); before > 0 && text[before-1] != ' ' && text[before-1] != '\t' && text[before-1] != '\n' && text[before-1] != ';' && text[before-1] != '{' {
		return source.Span{}, false
	}
	return source.Span{Start: at - len("const"), End: at}, true
}

// countMismatch reports a declaration or assignment whose two sides differ in length.
func (c *checker) countMismatch(left int32, right int32, what string, repeated bool) {
	nl, nr := c.tree.ListLen(left), c.tree.ListLen(right)
	first, last := c.tree.ListAt(right, 0), c.tree.ListAt(right, nr-1)
	d := diag.Diagnostic{
		Code:    diag.AssignmentCount,
		Message: plural(nl, what) + " cannot take " + plural(nr, "value"),
		Primary: diag.Label{Span: source.Span{Start: c.span(first).Start, End: c.span(last).End}, Text: plural(nr, "value")},
		Related: []diag.Label{{
			Span: source.Span{Start: c.span(c.tree.ListAt(left, 0)).Start, End: c.span(c.tree.ListAt(left, nl-1)).End},
			Text: plural(nl, what),
		}},
		Notes: []string{"each name on the left takes one value from the right"},
	}
	if repeated {
		d.Notes = []string{"this line gives no values, so it repeats those of the line above, and it must declare as many names"}
	}
	c.report(d)
}

// thereAre says that there are n of something: "there is 1 name", "there are 2 names".
func thereAre(n int, what string) string {
	if n == 1 {
		return "there is 1 " + what
	}
	return "there are " + plural(n, what)
}

// placesHelp says what to do where a number of values does not fit the number of names, or of variables, on the left.
func placesHelp(values int, places int, what string) string {
	if places > values {
		return "each value has one place: take " + plural(places-values, what) + " out"
	}
	return "give every value a place, and use `_` for a value that is not needed"
}

func plural(n int, what string) string {
	if n == 1 {
		return "1 " + what
	}
	return strconv.Itoa(n) + " " + what + "s"
}

// resolveVarSpec finds the types of the package variables one line declares, and
// checks their values.
func (c *checker) resolveVarSpec(spec int32) {
	n := c.tree.Node(spec)
	objs := []int32{}
	for k := 0; k < c.tree.ListLen(n.A); k++ {
		objs = append(objs, c.info.Ref[c.tree.ListAt(n.A, k)])
	}
	for _, obj := range objs {
		c.info.Objects[obj].state = resolving
	}
	declared := types.Invalid
	if n.B != 0 {
		// With a declared type the variables are known before their values are
		// checked: a value that refers back to them is a matter of initialization
		// order, not of types.
		declared = c.typ(n.B)
		for _, obj := range objs {
			c.info.Objects[obj].Type = declared
			c.info.Objects[obj].state = resolved
		}
	}
	if n.B != 0 && c.tree.ListLen(n.C) == 0 && c.needsValue(declared) {
		for _, obj := range objs {
			o := c.info.Objects[obj]
			if c.neverCleaned(obj, 0) {
				continue
			}
			c.noZero(o.Ident, declared, "variable `"+o.Name+"`", "declared without a value", "give it a value in the declaration: `var "+o.Name+" "+c.text(n.B)+" = ...`", true)
		}
	}
	c.depends = objs[0]
	outer := c.fn
	c.fn = inValue
	result, _, _, _ := c.initializers(n.A, declared, n.B, n.C, objs)
	c.fn = outer
	for k, obj := range objs {
		o := c.info.Objects[obj]
		if n.B == 0 {
			o.Type = result[k]
		}
		o.state = resolved
		c.info.Objects[obj] = o
		c.info.TypeOf[o.Ident] = o.Type
		if given := c.tree.ListLen(n.C); given > 0 || !c.needsValue(o.Type) {
			value := int32(0)
			if given == len(objs) {
				value = c.tree.ListAt(n.C, k)
			}
			c.neverCleaned(obj, value)
		}
	}
}

// lentAs reports whether a place that is borrowed with `&` has the methods of an
// interface type that a variable is declared with: the one way from the type of a
// place to another type that needs nothing built around the value. A union is built
// around one of its members, so it is not such a type.
func (c *checker) lentAs(x operand, declared types.Type) bool {
	T := &c.info.Types
	if declared == types.Invalid || !T.IsDynamic(declared) || T.IsUnion(declared) || T.IsDynamic(x.typ) {
		return false
	}
	if T.Under(x.typ) == types.KindParam {
		// The type parameter may stand for an interface type, and no interface value
		// holds a borrow of another interface value.
		if _, known := T.StandsFor(x.typ); !known {
			return false
		}
	}
	w := c.way(x, declared)
	return w.state == wayFound && len(w.steps) == 1 && w.steps[0].Kind == ConvInterface
}

// borrowAs reports a variable that is declared with a type from `&place`, when the
// value has that type only after a conversion: a borrow refers to the place, and a
// value of another type would be a value of its own.
func (c *checker) borrowAs(x operand, value int32, declared types.Type, name string, readOnly bool) {
	place := c.text(c.operandOf(value))
	if readOnly {
		// A window that the function may write through: a variable of an interface
		// type is lent a place that owns its slice, or one that is only read.
		c.report(diag.Diagnostic{
			Code:    diag.DependentEscapes,
			Message: "`" + c.text(value) + "` borrows a window, and `" + name + "` cannot be lent it as " + c.a(declared),
			Primary: diag.Label{Span: c.span(value), Text: "this refers to a `" + c.typeName(x.typ) + "` that is a view of elements another slice owns"},
			Notes:   []string{"a variable of an interface type that is declared from `&place` is lent the place: for a slice that is the variable or the element that owns it, which a method of the interface may be allowed to grow, or a slice that the function only reads. A window that can be written through is neither: it has no place that could grow"},
			Help:    []string{"declare the borrow as what it is, `" + name + " := " + c.text(value) + "`: the methods of `" + c.typeName(x.typ) + "` that do not grow it can be called on it, and it can be passed where " + c.a(declared) + " is asked for"},
		})
		return
	}
	if T := &c.info.Types; T.Under(x.typ) == types.KindParam && T.IsDynamic(declared) {
		p := c.typeName(x.typ)
		d := diag.Diagnostic{
			Code:    diag.DependentEscapes,
			Message: "`" + c.text(value) + "` borrows `" + place + "`, and a borrow of a `" + p + "` cannot be stored in " + c.a(declared),
			Primary: diag.Label{Span: c.span(value), Text: "this refers to a `" + p + "` where it is"},
			Notes: []string{
				"`" + p + "` may stand for an interface type, and no interface value holds a borrow of another interface value: " + c.a(declared) + " made from a borrow is lent the place, which works for a value of a type that is known when the program is compiled",
				"the function is checked once, for every type `" + p + "` may stand for",
			},
			Help: []string{"declare the borrow as what it is, `" + name + " := " + c.text(value) + "`; where a function takes " + c.a(declared) + ", pass `" + place + "` to it"},
		}
		if label, ok := c.declaredParam(x.typ); ok {
			d.Related = append(d.Related, label)
		}
		c.report(d)
		return
	}
	c.report(diag.Diagnostic{
		Code:    diag.DependentEscapes,
		Message: "`" + c.text(value) + "` borrows `" + place + "`, and a borrow cannot be stored in " + c.a(declared),
		Primary: diag.Label{Span: c.span(value), Text: "this refers to a `" + c.typeName(x.typ) + "` where it is"},
		Notes:   []string{"a variable that is declared with `&` refers to a value that another place owns, and " + c.a(declared) + " holds a value of its own: a borrow can be read, written through and passed as an argument, and it is never wrapped into another type"},
		Help:    []string{"declare the borrow as what it is, `" + name + " := " + c.text(value) + "`: the methods of `" + c.typeName(x.typ) + "` can be called on it; " + c.a(declared) + " is made from a value of its own, which `&` never gives"},
	})
}

// initializers checks the values of a `var` declaration against its names and returns
// the type of each variable. typeNode is the type the declaration names, or 0. The list that is
// returned last is that of the values: where they are those of one call and borrow, it has a
// part of the call for each name.
func (c *checker) initializers(names int32, declared types.Type, typeNode int32, values int32, globals []int32) ([]types.Type, []local, []int32, int32) {
	typed, what := typeNode != 0, "variable"
	nl, nr := c.tree.ListLen(names), c.tree.ListLen(values)
	result := make([]types.Type, nl)
	kinds := make([]local, nl)
	roots := make([]int32, nl)
	for i := 0; i < nl; i++ {
		result[i] = declared
	}
	switch {
	case nr == 0:
		return result, kinds, roots, values
	case nr == nl:
		for i := 0; i < nr; i++ {
			value := c.tree.ListAt(values, i)
			name := c.tree.Name(c.tree.ListAt(names, i))
			if len(globals) == 0 && name == "_" && !c.isBorrow(value) {
				// The blank name takes no value (ruling of 2026-12-13): what is
				// written for it is looked at where it is, as in `_ = x`, and
				// nothing is moved out of its place.
				if typed {
					c.expects(value, declared, "variable `_`")
				}
				if !typed || c.info.Types.Under(declared) == types.KindFunc {
					// A value of another declared type may be wrapped into it, and is
					// then held for as long as that takes.
					c.expect(value, useDropped)
				}
				x := c.expr(value)
				if typed {
					c.assign(&x, declared, "variable `_`", typeNode)
					continue
				}
				c.single(&x)
				c.defaultType(&x)
				result[i] = types.Invalid
				if x.mode != modeInvalid {
					result[i] = x.typ
				}
				continue
			}
			if len(globals) == 0 {
				// A local variable: an owner, a window or a borrow, by its value.
				if typed {
					c.expects(value, declared, "variable `"+name+"`")
				}
				x, kind := c.initial(value, name, typed, declared)
				switch {
				case x.mode == modeInvalid:
				case typed && c.isBorrow(value) && c.tree.Node(c.strip(c.operandOf(value))).Kind != syntax.NodeSlice && c.otherForm(x.typ, declared):
					// A place that is borrowed is of one type, and the variable asks
					// for another of the same form.
					c.lentAsOther(value, x.typ, declared, "variable `"+name+"`", typeNode, []string{}, false, false)
					x.mode = modeInvalid
				case typed && (kind.borrow || (kind.window && kind.stands) || (kind.window && kind.ro && c.isBorrow(value) && c.tree.Node(c.strip(c.operandOf(value))).Kind != syntax.NodeSlice)) && c.lentAs(x, declared):
					// An interface value that is lent the place, as a parameter
					// declared `inout` with an interface type is (ruling of
					// 2026-12-13): its methods are called on the place, it is passed
					// on, and it is never stored or returned. A place that owns its
					// slice is lent like any other, and so is a slice that can only
					// be read, for reading; a window that is cut where it is written
					// is no place, and is lent to a call only.
					steps := c.way(x, declared).steps
					if c.storedAsInterface(c.span(value), x.typ, steps, "declare the borrow as what it is, `"+name+" := "+c.text(value)+"`") {
						x.mode = modeInvalid
						break
					}
					c.info.Conv[x.node] = c.steps(steps, x.typ)
					kind = local{borrow: true, seen: true, ro: kind.ro}
				case typed && (kind.window || kind.borrow):
					if w := c.way(x, declared); declared != types.Invalid && (w.state != wayFound || len(w.steps) != 0) {
						if w.state == wayFound && !(x.window && c.info.Types.Under(x.typ) == types.KindSlice) {
							// A borrow of a place fits, but only wrapped, and a
							// borrow is never wrapped.
							c.borrowAs(x, value, declared, name, kind.window && c.info.Types.Under(x.typ) == types.KindSlice && c.lentAs(x, declared))
						} else if kind.window && w.state == wayFound {
							// The value fits, but only wrapped, and a window is never
							// wrapped: say that, not that the types differ.
							c.noWindow(x, "stored in "+c.a(declared))
						} else if c.unsaid(x.typ, declared) {
							// The variable stands for a value that is lent as a whole, and so it does
							// where the conversion is written.
							c.cleanupUnsaid(value, "`"+c.text(value)+"` is "+c.describe(x), x.typ, declared, "variable `"+name+"`", typeNode)
						} else if in := c.wrappedUnsaid(x.typ, declared); in != types.Invalid {
							// A window or a borrow gives no value away, so the
							// conversion is named and not offered as a fix.
							c.cleanupUnsaidIn(value, "`"+c.text(value)+"` is "+c.describe(x), x.typ, in, declared, "variable `"+name+"`", typeNode, false, false)
						} else if c.isBorrow(value) && c.renamedApart(x.typ, declared) {
							// The place itself is lent under the other name, by a conversion.
							place := x
							place.node, place.amp = c.operandOf(value), false
							c.lentRenamed(value, place, declared, "variable `"+name+"`", typeNode, false)
						} else {
							c.wrongType(value, c.kindOf(x), c.describe(x), declared, "variable `"+name+"`", typeNode, false)
						}
						x.mode = modeInvalid
					}
				case typed:
					c.assign(&x, declared, "variable `"+name+"`", typeNode)
				}
				if x.mode != modeInvalid {
					kinds[i], roots[i] = kind, x.root
				} else {
					kinds[i].failed = true
				}
				if !typed {
					result[i] = types.Invalid
					if x.mode != modeInvalid {
						result[i] = x.typ
					}
				}
				continue
			}
			// Each package variable with a value of its own is a step of
			// initialization of its own.
			c.depends = globals[i]
			if typed {
				c.expects(value, declared, "variable `"+name+"`")
			}
			x := c.expr(value)
			before := x
			if typed {
				c.assign(&x, declared, "variable `"+name+"`", typeNode)
			} else {
				c.single(&x)
				c.defaultType(&x)
				result[i] = types.Invalid
				if x.mode != modeInvalid {
					result[i] = x.typ
				}
			}
			c.noWindow(x, "stored in the package variable `"+name+"`")
			c.given(before, &x, "stored in the package variable `"+name+"`")
			if x.mode == modeInvalid && !typed {
				result[i] = types.Invalid
			}
		}
	case nr == 1:
		value, amp := c.tree.ListAt(values, 0), int32(0)
		if c.isBorrow(value) && c.lentUnder(value) {
			amp, value = value, c.operandOf(value)
		}
		c.ampBefore(amp, value)
		x := c.expr(value)
		if parts, ok := c.partsFor(x, nl, names, amp); ok && len(globals) == 0 {
			return c.initializers(names, declared, typeNode, parts, globals)
		} else if ok && c.lendsPart(x) {
			c.notYet(c.span(value), "calls that lend a place, as the value of several package variables,", []string{"declare the variables without a value, and give them theirs in the function `init`"})
			x = invalid()
		} else if amp != 0 && x.parts == 0 && x.mode != modeInvalid {
			c.notLentAnd(amp, x)
			x = invalid()
		}
		if x.mode == modeInvalid {
			for i := 0; i < nl; i++ {
				if !typed {
					result[i] = types.Invalid
				}
			}
			return result, kinds, roots, values
		}
		if x.mode != modeValue || c.info.Types.Kind(x.typ) != types.KindTuple || c.info.Types.Count(x.typ) != nl {
			c.several(&x, names, value, what) // which says why there is one value and not nl
			c.discard(&x)
			for i := 0; i < nl; i++ {
				if !typed {
					result[i] = types.Invalid
				}
			}
			return result, kinds, roots, values
		}
		for i := 0; i < nl; i++ {
			part := c.info.Types.At(x.typ, i)
			if typed {
				c.assignable(part, declared, value, i, "result "+strconv.Itoa(i+1)+" of `"+c.text(value)+"`", "variable `"+c.tree.Name(c.tree.ListAt(names, i))+"`", typeNode)
			} else {
				result[i] = part
			}
		}
	default:
		c.countMismatch(names, values, what, false)
		for i := 0; i < nr; i++ {
			x := c.expr(c.tree.ListAt(values, i))
			c.discard(&x)
		}
		for i := 0; i < nl; i++ {
			if !typed {
				result[i] = types.Invalid
			}
		}
	}
	return result, kinds, roots, values
}

// signature resolves the parameter and result types of a function and creates their
// objects.
func (c *checker) signature(fi int32) {
	f := c.info.Funcs[fi]
	c.info.Objects[f.Object].state = resolving
	decl := c.tree.Node(f.Decl)
	sig := c.tree.Node(decl.B)
	if decl.D != 0 {
		// A receiver whose type could not be found is declared all the same, with the
		// invalid type, so that the body can name it without a second message.
		recv := c.tree.Node(decl.D)
		o := Object{Kind: ObjVar, Type: f.RecvType, Func: fi, Param: true, Ident: recv.A, state: resolved}
		if recv.A != 0 {
			o.Name = c.tree.Name(recv.A)
		}
		switch {
		case recv.Flag&syntax.FlagInout != 0:
			o.Mode = types.ModeInout
		case recv.Flag&syntax.FlagSink != 0:
			o.Mode = types.ModeSink
		}
		if recv.Flag&syntax.FlagVar != 0 && o.Mode == types.ModeInout {
			from := c.span(decl.D).Start
			if recv.A != 0 {
				from = c.span(recv.A).End
			}
			o.Whole = c.wholeSlice(f.RecvType, "receiver", o.Name, from, c.span(recv.B).Start)
		}
		f.Recv = c.add(o)
		if f.RecvType != types.Invalid {
			c.info.TypeOf[recv.B] = f.RecvType
		}
	}
	paramTypes := []types.Type{}
	paramModes := []types.Mode{}
	paramWholes := []bool{}
	variadic := false
	count := c.tree.ListLen(sig.A)
	each := c.sharedMeant(sig.A, "parameter")
	eachMark, markType := int32(0), types.Invalid
	if each == 0 {
		if eachMark = c.markMeant(sig.A, "parameter"); eachMark != 0 {
			markType = c.info.Types.Mutating(c.withoutOnce(c.sigType(eachMark, f.Abstract)))
		}
	}
	for i := 0; i < count; i++ {
		group := c.tree.ListAt(sig.A, i)
		g := c.tree.Node(group)
		meant := c.nameAsType(sig.A, i, 0, "parameter")
		t := types.Invalid
		if each != 0 {
			meant, t = g.B, c.sigType(each, f.Abstract)
		} else if eachMark != 0 {
			meant, t = g.B, markType
		} else if meant == 0 {
			t = c.sigType(g.B, f.Abstract)
		}
		mode := types.ModeDefault
		switch {
		case g.Flag&syntax.FlagInout != 0:
			mode = types.ModeInout
		case g.Flag&syntax.FlagSink != 0:
			mode = types.ModeSink
		}
		if mode == types.ModeDefault && c.tree.ListLen(g.A) == 1 && (decl.Kind == syntax.NodeFuncType || decl.Kind == syntax.NodeMethodSpec) {
			// `func(inout []byte)`: the word is the name of the parameter, and where a
			// name has no use it was meant as the mode. The signature is checked as
			// it was meant, so that one mistake gives one message.
			mode = c.modeAsName(c.tree.ListAt(g.A, 0), decl.Kind == syntax.NodeMethodSpec)
		}
		typesNamed := []types.Type{}
		if decl.Kind == syntax.NodeFuncType || decl.Kind == syntax.NodeMethodSpec {
			// `func(int, inout []byte)`: two names in front of one type, as in Go, where
			// a type and a mode were meant.
			if meant, named := c.modeAmongTypes(group, f.Abstract); len(named) > 0 {
				mode, typesNamed = meant, named
			}
		}
		if mode == types.ModeInout && g.Flag&syntax.FlagVariadic != 0 {
			at := c.modeSpan(group)
			written := pick(g.Flag&syntax.FlagVar != 0, "inout var", "inout")
			c.report(diag.Diagnostic{
				Code:    diag.InvalidVariadic,
				Message: "a `...` parameter cannot be `inout`",
				Primary: diag.Label{Span: source.Span{Start: at.Start, End: at.Start + len("inout")}, Text: "the values of a `...` parameter are put in a slice made for the call"},
				Notes:   []string{"`inout` lends a variable of the caller for writing, and the slice of a `...` parameter belongs to no variable: what the function changed would be lost when it returns"},
				Fixes:   []diag.Fix{{Span: at, Replacement: "", Text: "remove `" + written + "`"}},
				Help:    []string{"to change a slice of the caller, declare the parameter `" + written + " []" + c.text(g.B) + "`, without `...`"},
			})
			mode = types.ModeDefault
		}
		if mode == types.ModeDefault && g.Flag&syntax.FlagVariadic == 0 && c.tree.Node(c.strip(g.B)).Kind == syntax.NodeFuncType {
			// A function type written as the type of a parameter in the default mode
			// is a `mutating func`, with the word or without it: the function is lent
			// for the call with nothing else reaching it, so it may be any function,
			// and a call through the parameter is a write of it.
			t = c.info.Types.Mutating(t)
		}
		if inner := c.tree.Node(c.strip(g.B)); mode == types.ModeDefault && g.Flag&syntax.FlagVariadic == 0 && inner.Kind == syntax.NodeOptionalType && c.tree.Node(c.strip(inner.A)).Kind == syntax.NodeFuncType && t != types.Invalid {
			// The rule reaches through one optional (ruling of 2026-12-17): an
			// optional callback is lent to be called as a callback is, so the
			// function it may hold is a `mutating func`, with the word or without.
			t = c.info.Types.Optional(c.info.Types.Mutating(c.info.Types.Elem(t)))
		}
		whole := false
		if g.Flag&syntax.FlagVar != 0 && mode == types.ModeInout {
			from, name := c.span(group).Start, ""
			if names := c.tree.ListLen(g.A); names > 0 {
				last := c.tree.ListAt(g.A, names-1)
				from, name = c.span(last).End, c.tree.Name(last)
				if names > 1 {
					name = ""
				}
			}
			whole = c.wholeSlice(t, "parameter", name, from, c.span(g.B).Start)
		}
		if mode == types.ModeInout && !whole && t != types.Invalid && c.info.Types.IsOnce(t) {
			c.onceLent(group, t)
			t = types.Invalid // a call in the body is no second mistake
		}
		if g.Flag&syntax.FlagVariadic != 0 {
			switch {
			case f.Extern || f.Called:
				t = types.Invalid // a `...` of C has no type, wherever it stands: said where the signature is checked
			case i != count-1 || c.tree.ListLen(g.A) > 1:
				c.report(diag.Diagnostic{
					Code:    diag.InvalidVariadic,
					Message: "only the last parameter of a function can be variadic",
					Primary: diag.Label{Span: c.span(group), Text: "`...` on a parameter that is not the last one"},
					Notes:   []string{"a variadic parameter takes every argument from its position on, so nothing can come after it"},
				})
				t = types.Invalid
			case t != types.Invalid:
				if c.info.Types.IsMutating(t) {
					// The slice of a `...` parameter is only read, and a call through
					// a `mutating func` is a write: no element could ever be called
					// (ruling of 2026-12-17). Said here, where the mistake is made.
					name, elem := "fs", c.typeName(t)
					if c.tree.ListLen(g.A) == 1 {
						name = c.tree.Name(c.tree.ListAt(g.A, 0))
					}
					d := diag.Diagnostic{
						Code:    diag.InvalidVariadic,
						Message: "a `...` parameter cannot hold functions of the type `" + elem + "`",
						Primary: diag.Label{Span: c.span(g.B), Text: "no function in this parameter could be called"},
						Notes:   []string{"the values of a `...` parameter are put in a slice made for the call, which the function only reads; a call through a `mutating func` is a write of the place that holds it, so a function in that slice could never be called"},
						Help:    []string{"to take functions that change what they captured, declare the parameter `" + name + " inout []" + elem + "`; the caller then lends a slice of them, as in `&" + name + "`"},
					}
					if c.info.Types.IsOnce(t) {
						d.Notes = []string{"the values of a `...` parameter are put in a slice made for the call, which the function only reads; a call of a `once func` uses it up, so a function in that slice could never be called"}
						d.Help = []string{"to take functions that are called at most once, declare the parameter `" + name + " sink []" + elem + "`, and take them out with `pop(&" + name + ")`; the caller then gives a slice of them away"}
						if c.info.Types.Underlying(t) == t {
							d.Help = append(d.Help, "where the functions give away nothing they captured, write the type without `once`: `"+name+" ..."+c.typeName(c.info.Types.Promising(t))+"`")
							t = c.info.Types.Promising(t)
						}
					} else if c.info.Types.Underlying(t) == t {
						d.Help = append(d.Help, "where the functions change nothing they captured, write the type without `mutating`: `"+name+" ..."+c.typeName(c.info.Types.Promising(t))+"`")
						// The body is checked as if the word were not there, so that
						// one mistake gives one message.
						t = c.info.Types.Promising(t)
					}
					c.report(d)
				}
				t = c.info.Types.Slice(t)
				variadic = true
			}
		}
		names := c.tree.ListLen(g.A)
		for k := 0; k < max(names, 1); k++ {
			o := Object{Kind: ObjVar, Type: t, Func: fi, Param: true, Mode: mode, Whole: whole, state: resolved}
			if k < len(typesNamed) {
				o.Type, o.Mode = typesNamed[k], types.ModeDefault
			}
			if names > 0 {
				o.Ident = c.tree.ListAt(g.A, k)
				o.Name = c.tree.Name(o.Ident)
				c.info.TypeOf[o.Ident] = o.Type
				c.paramGroup[o.Ident] = group
			} else if _, known := c.markNoName[fi]; !known && c.tree.Node(c.strip(g.B)).Kind == syntax.NodeFuncType && c.tree.Node(c.strip(g.B)).Flag&(syntax.FlagMutating|syntax.FlagOnce) != 0 {
				c.markNoName[fi] = c.strip(g.B)
			}
			if names > 0 {
			} else if meant != 0 {
				o.Ident, o.Name = meant, c.nameMeant(meant)
			}
			f.Params = append(f.Params, c.add(o))
			paramTypes = append(paramTypes, o.Type)
			paramModes = append(paramModes, o.Mode)
			paramWholes = append(paramWholes, whole)
		}
	}
	resultTypes := []types.Type{}
	each = c.sharedMeant(sig.B, "result")
	eachMark, markType = 0, types.Invalid
	if each == 0 {
		if eachMark = c.markMeant(sig.B, "result"); eachMark != 0 {
			markType = c.withoutOnce(c.sigType(eachMark, f.Abstract))
		}
	}
	for i := 0; i < c.tree.ListLen(sig.B); i++ {
		group := c.tree.ListAt(sig.B, i)
		g := c.tree.Node(group)
		meant := c.nameAsType(sig.B, i, sig.C, "result")
		t := types.Invalid
		if each != 0 {
			meant, t = g.B, c.sigType(each, f.Abstract)
		} else if eachMark != 0 {
			meant, t = g.B, markType
		} else if meant == 0 {
			t = c.sigType(g.B, f.Abstract)
		}
		if g.Flag&syntax.FlagVariadic != 0 {
			c.report(diag.Diagnostic{
				Code:    diag.InvalidVariadic,
				Message: "a result cannot be variadic",
				Primary: diag.Label{Span: c.span(group), Text: "`...` is only for the last parameter"},
				Help:    []string{"to return any number of values, return a slice: `[]" + c.text(g.B) + "`"},
			})
			t = types.Invalid
		}
		names := c.tree.ListLen(g.A)
		for k := 0; k < max(names, 1); k++ {
			o := Object{Kind: ObjVar, Type: t, Func: fi, Result: true, state: resolved}
			if names > 0 {
				o.Ident = c.tree.ListAt(g.A, k)
				o.Name = c.tree.Name(o.Ident)
				c.info.TypeOf[o.Ident] = t
				// A named result of a type without a zero value has no value until
				// the body assigns it, which the ownership checker sees to. One of the
				// type `! E` starts as success.
			} else if meant != 0 {
				o.Ident, o.Name = meant, c.nameMeant(meant)
			}
			f.Results = append(f.Results, c.add(o))
			resultTypes = append(resultTypes, t)
		}
	}
	results := c.info.Types.Tuple(resultTypes)
	if sig.C == 0 && len(resultTypes) == 1 && c.info.Types.Kind(resultTypes[0]) == types.KindResult {
		only := c.tree.Node(c.tree.ListAt(sig.B, 0))
		if c.tree.ListLen(only.A) == 0 {
			// The one result is a result type under another name, an alias. The alias is
			// the type itself, so the function can fail, as if the `!` stood here.
			T := &c.info.Types
			whole := resultTypes[0]
			f.Fails, f.Err, f.Through = true, T.Err(whole), only.B
			values := []types.Type{T.Value(whole)}
			if T.Kind(values[0]) == types.KindTuple {
				values = []types.Type{}
				for i := 0; i < T.Count(T.Value(whole)); i++ {
					values = append(values, T.At(T.Value(whole), i))
				}
			}
			f.Results = []int32{}
			for _, t := range values {
				f.Results = append(f.Results, c.add(Object{Kind: ObjVar, Type: t, Func: fi, Result: true, state: resolved}))
			}
		}
	}
	if sig.C != 0 {
		// `T ! E`: the call yields one value, a result that holds the values or the error.
		f.Fails = true
		f.Err = c.sigType(sig.C, f.Abstract)
		c.composed(decl.B)
		if f.Err != types.Invalid && len(resultTypes) != 1 && !c.errorHandled(f.Err, sig.C) {
			// With one value the check of the two types says so.
			f.Err = types.Invalid
		}
		value, valid := results, f.Err != types.Invalid
		for _, t := range resultTypes {
			valid = valid && t != types.Invalid
		}
		if valid && len(resultTypes) == 1 {
			value = resultTypes[0]
			valueNode := c.tree.Node(c.tree.ListAt(sig.B, 0)).B
			switch {
			case f.Abstract:
				// The interface may be one of the two types, and is not complete yet.
				c.pairs = append(c.pairs, resultPair{value: value, err: f.Err, valueNode: valueNode, errNode: sig.C})
			case !c.distinct(value, f.Err, valueNode, sig.C):
				f.Err = types.Invalid
				valid = false
			}
		}
		if valid {
			results = c.info.Types.Tuple([]types.Type{c.result(value, f.Err, sig.C)})
		}
	}
	f.Sig = c.info.Types.Func(paramTypes, paramModes, paramWholes, variadic, results)
	if decl.Kind == syntax.NodeFuncLit || decl.Kind == syntax.NodeMethodSpec {
		c.composed(f.Decl)
	}
	seen := map[types.Type]bool{}
	for _, t := range resultTypes {
		c.readAhead(t, seen)
	}
	if c.viewResult(resultTypes) >= 0 {
		for _, t := range paramTypes {
			c.readAhead(t, seen)
		}
	}
	if decl.Kind == syntax.NodeMethodSpec && (c.hasClause(sig) || c.viewResult(resultTypes) >= 0) {
		f.Recv = c.receiverOf(fi, decl)
	}
	sources, ok := c.fromClause(fi, f, resultTypes)
	if !c.hasClause(sig) && !f.Extern && !f.Called {
		sources, ok = c.viewSource(fi, f, resultTypes)
	}
	if ok {
		// The clause is part of the type, and is kept nowhere else: see types.Borrowing
		// and Info.Sources.
		c.withClause(&f, types.Clause{Sources: sources, Lends: c.lending(sig, sources, resultTypes)})
		if src := c.info.Source(f); src != 0 && c.info.Objects[src].Mode == types.ModeSink && !c.info.Types.HoldsBorrow(c.info.Objects[src].Type) {
			// The function value that an adapter takes over may borrow, and the
			// adapter cannot know: inside, it is a value that does.
			c.info.Objects[src].Lenders = []lender{{root: src}}
		}
	}
	if sig.Flag&syntax.FlagVariadic != 0 {
		f.Sig = c.info.Types.WithDots(f.Sig)
	}
	f.Waits = c.info.Funcs[fi].Waits
	if c.hasClause(sig) && !c.info.Types.Borrows(f.Sig) && f.Waits == 0 {
		// The clause was refused, and the message said why: what the body returns is not
		// measured against a signature that the program did not write.
		f.Waits = -1
	}
	if !ok && !c.hasClause(sig) && f.Waits == 0 {
		f.Waits = c.clauseAsked(f)
	}
	c.info.Funcs[fi] = f
	if f.Method && f.RecvType != types.Invalid && c.sound(fi) {
		c.info.Types.SetMethodSig(f.RecvType, f.Name, f.Sig)
	}
	o := c.info.Objects[f.Object]
	o.Type, o.state = f.Sig, resolved
	c.info.Objects[f.Object] = o
	if f.Extern || f.Called {
		c.externSignature(fi)
	}
}

// nameAsType reports `err ! error` as a parameter or a result, where nothing declares a type
// `err`: it is read as one type, and was most likely meant as a name and the type `! error`,
// which takes parentheses. list has the parameters or the results of the signature, and i is
// the one to look at; failure is the error type that the signature has after the results. It
// returns the name, for the body to use without a second message, and zero where there is
// nothing to report.
func (c *checker) nameAsType(list int32, i int, failure int32, what string) int32 {
	g := c.tree.Node(c.tree.ListAt(list, i))
	ident, err := g.B, failure
	inside := false
	if n := c.tree.Node(g.B); n.Kind == syntax.NodeResultType {
		ident, err, inside = n.A, n.B, true
	}
	if c.tree.ListLen(g.A) > 0 || g.Flag != 0 || ident == 0 || err == 0 || c.tree.Node(ident).Kind != syntax.NodeIdent {
		return 0
	}
	name := c.tree.Name(ident)
	if _, known := later(name); known || name == "init" || name == "nil" || c.lookup(name) != 0 || c.byDot(name) {
		return 0
	}
	if _, kind, found := c.similar(name, false); found && kind == "type" && name != "err" {
		return 0 // a type whose name is misspelled
	}
	at := c.span(ident)
	written := name + " ! " + c.text(err)
	d := diag.Diagnostic{
		Code:    diag.Undefined,
		Message: "undefined type `" + name + "`",
		Primary: diag.Label{Span: at, Text: "this is read as a type, and nothing with this name is declared"},
		Notes:   []string{"`" + written + "` is one type: a value of the type `" + name + "`, or an error"},
	}
	if name != "err" && name != "_" {
		d.Help = []string{"declare the type `" + name + "`, if the " + what + " has a value of that type"}
	}
	// All parameters have names or none has, and so have the results; and a result that may
	// fail has no second error after it.
	fits := true
	for k := 0; k < c.tree.ListLen(list); k++ {
		other := c.tree.Node(c.tree.ListAt(list, k))
		fits = fits && (k == i || c.tree.ListLen(other.A) > 0)
	}
	fixed := name + " (! " + c.text(err) + ")"
	text := "for a " + what + " named `" + name + "` that holds only an error, put its type in parentheses"
	switch {
	case name[0] >= 'A' && name[0] <= 'Z':
		// The name of a type.
	case inside && failure != 0:
		d.Help = append(d.Help, "a function has one error: for a "+what+" named `"+name+"` that holds only an error, write `("+fixed+")` and no second `!`")
	case !fits:
		d.Help = append(d.Help, text+", `"+fixed+"`, and give every other "+what+" a name too")
	default:
		whole, outer, ok := c.namedError(at, c.span(err))
		if outer || (!ok && what == "result") {
			fixed = "(" + fixed + ")"
		}
		if ok {
			d.Fixes = []diag.Fix{{Span: whole, Replacement: fixed, Text: text}}
		} else {
			d.Help = append(d.Help, text+": `"+fixed+"`")
		}
	}
	c.report(d)
	return ident
}

// namedError returns what a fix has to replace where `err ! error` was meant as a name and
// the type `! error`: from the name to the end of the type, with the parentheses that stand
// around either. outer says that the new text needs parentheses of its own, since a result
// that has a name stands in them. ok is false where a comment stands between the parts, and
// what the text has there is better left to the one who wrote it.
func (c *checker) namedError(name source.Span, err source.Span) (whole source.Span, outer bool, ok bool) {
	all := c.tree.File.Text
	whole = source.Span{Start: name.Start, End: err.End}
	between := all[name.End:err.Start]
	before := strings.TrimRight(all[:name.Start], " \t\r\n")
	line := before[strings.LastIndexByte(before, '\n')+1:]
	if strings.Contains(between, "/") || strings.HasSuffix(before, "/") || strings.Contains(line, "//") {
		return whole, false, false
	}
	// The error type may stand in parentheses, which are no part of it.
	for n := strings.Count(between, "("); n > 0; n-- {
		for whole.End < len(all) && strings.IndexByte(" \t\r\n", all[whole.End]) >= 0 {
			whole.End++
		}
		if whole.End == len(all) || all[whole.End] != ')' {
			return whole, false, false
		}
		whole.End++
	}
	// `(err) ! error`: the parentheses are around the name alone.
	closed := strings.Count(between, ")")
	for n := closed; n > 0; n-- {
		if !strings.HasSuffix(before, "(") {
			return whole, false, false
		}
		whole.Start = len(before) - 1
		before = strings.TrimRight(before[:whole.Start], " \t\r\n")
	}
	return whole, closed > 0 || strings.HasSuffix(before, ")"), true
}

// sigType resolves the type of a parameter or a result. A method that an interface asks
// for may name the interface itself, as in `Next() Node`: a signature does not hold its
// types, so this is no type that contains itself.
func (c *checker) sigType(node int32, abstract bool) types.Type {
	if !abstract {
		return c.typ(node)
	}
	c.indirect++
	t := c.typeExpr(node)
	c.indirect--
	return t
}

// sound reports whether every type in the signature of a function was found.
func (c *checker) sound(fi int32) bool {
	f := c.info.Funcs[fi]
	for _, p := range f.Params {
		if c.info.Objects[p].Type == types.Invalid {
			return false
		}
	}
	for _, r := range f.Results {
		if c.info.Objects[r].Type == types.Invalid {
			return false
		}
	}
	return !f.Fails || f.Err != types.Invalid
}

// ---- Types

// typ resolves a type written in an expression or a declaration of a value.
func (c *checker) typ(node int32) types.Type {
	if t, ok := c.typesAhead[node]; ok {
		delete(c.typesAhead, node)
		return t
	}
	outer := c.indirect
	c.indirect = 0
	t := c.typeExpr(node)
	c.indirect = outer
	return t
}

// typeExpr resolves a type expression.
func (c *checker) typeExpr(node int32) types.Type {
	t := c.typeOf(node)
	if t != types.Invalid && !c.asConstraint[node] && c.inPlaceOf == 0 {
		t = c.forValue(node, t)
	}
	if c.typesDone && c.info.Types.GivenUp(t) {
		// What is wrong with the type was said where it is declared. The declarations of
		// types go on with it, so that each of them is told of its own mistakes.
		t = types.Invalid
	}
	c.info.TypeOf[node] = t
	if t != types.Invalid && c.inPlaceOf == 0 {
		c.composed(node)
	}
	return t
}

func (c *checker) typeOf(node int32) types.Type {
	if c.tree.Node(node).Kind == syntax.NodeSelector {
		// A type of another package, `shapes.Circle`, becomes one name.
		c.qualify(node)
		if c.refusedName[node] {
			return types.Invalid
		}
	}
	n := c.tree.Node(node)
	switch n.Kind {
	case syntax.NodeSelector:
		d := diag.Diagnostic{
			Code:    diag.NotAType,
			Message: "`" + c.text(node) + "` is not a type",
			Primary: diag.Label{Span: n.Span, Text: "a type is expected here"},
			Notes:   []string{"a type of another package is written `pkg.Name`, where `pkg` is a package that this file imports"},
		}
		if q := n.A; c.tree.Node(q).Kind == syntax.NodeIdent {
			if obj := c.lookup(c.tree.Name(q)); obj == 0 {
				c.undefinedType(q)
				return types.Invalid
			} else if at := c.info.Objects[obj].Ident; at != 0 {
				c.info.Objects[obj].Used = true
				d.Primary.Text = "a type is expected here, and `" + c.tree.Name(q) + "` is a " + c.what(obj) + ", not a package"
				d.Related = []diag.Label{{Span: c.span(at), Text: "`" + c.tree.Name(q) + "` is declared here"}}
			}
		}
		c.report(d)
		return types.Invalid
	case syntax.NodeIdent:
		name := c.tree.Name(node)
		obj := c.lookup(name)
		if obj == 0 {
			c.undefinedType(node)
			return types.Invalid
		}
		c.info.Ref[node] = obj
		o := c.info.Objects[obj]
		if o.Kind == ObjGeneric {
			c.bareGeneric(node, obj, true)
			return types.Invalid
		}
		if o.Kind != ObjType {
			c.notAType(node, obj)
			return types.Invalid
		}
		if o.generic != 0 {
			c.bareType(node, obj)
			return types.Invalid
		}
		if o.arg && !c.argInPlace(o.Type) {
			return types.Invalid
		}
		named := o.Type != types.Invalid && c.info.Types.Kind(o.Type) == types.KindNamed
		switch {
		case o.state == resolved:
		case c.isAlias(obj) && (o.state == resolving || c.indirect > 0):
			// Another name that is not resolved yet stands for the type that its
			// declaration writes, read in its place.
			return c.aliasInPlace(node, obj, []types.Type{})
		case o.state == resolving && named && (c.indirect > 0 || c.aroundList(obj)):
			// The type refers to itself through a slice or a map, which is fine, or through a
			// list of type parameters. One that holds itself on another way as well is found
			// once every type is known (see holdsItself).
		case o.state == resolving:
			c.recursive(node, obj)
			return types.Invalid
		case named && c.indirect > 0:
			// Its underlying type is not needed yet.
		default:
			c.resolve(obj)
		}
		if t := c.info.Objects[obj].Type; (t == types.NoCopy || c.info.Types.IsNoShare(t)) && node != c.fieldType {
			c.noCopyHere(node, t)
			return types.Invalid
		} else if why := c.opaque(t); why != "" && node != c.behind {
			c.onlyBehind(node, t, why)
			return types.Invalid
		}
		if c.isDraft[obj] && c.isAlias(obj) {
			// What it stands for may be another type when it is read again.
			c.inDoubt()
		}
		c.names(c.info.Objects[obj].Type)
		return c.info.Objects[obj].Type
	case syntax.NodeParen:
		return c.typeExpr(n.A)
	case syntax.NodeArrayType:
		if n.Flag&syntax.FlagEllipsis != 0 {
			c.report(diag.Diagnostic{
				Code:    diag.InvalidArrayLength,
				Message: "`[...]` needs a composite literal to count",
				Primary: diag.Label{Span: c.span(node), Text: "there are no elements here to take the length from"},
				Notes:   []string{"`[...]T{a, b, c}` is an array as long as the list of its elements; without the list the length must be written"},
			})
			c.typeExpr(n.B)
			return types.Invalid
		}
		if c.listMeant(node) {
			return types.Invalid
		}
		length, ok := c.arrayLength(n.A)
		elem := c.typeExpr(n.B)
		if !ok || elem == types.Invalid {
			return types.Invalid
		}
		return c.info.Types.Array(elem, length)
	case syntax.NodeSliceType:
		c.indirect++
		elem := c.typeExpr(n.A)
		c.indirect--
		if elem == types.Invalid {
			return types.Invalid
		}
		return c.info.Types.Slice(elem)
	case syntax.NodeMapType:
		c.indirect++
		key := c.typeExpr(n.A)
		value := c.typeExpr(n.B)
		c.indirect--
		if key == types.Invalid || value == types.Invalid {
			return types.Invalid
		}
		if c.inList > 0 && c.info.Types.Mentions(key) {
			// The constraints of the list that is being read are not all known yet.
			c.keysLater = append(c.keysLater, keyLater{node: n.A, key: key, file: c.file})
		} else if c.inPlaceOf == 0 && !c.mapKey(n.A, key) {
			return types.Invalid
		}
		return c.info.Types.Map(key, value)
	case syntax.NodeStructType:
		return c.structType(node)
	case syntax.NodeOptionalType:
		elem := c.typeExpr(n.A)
		if elem == types.Invalid {
			return types.Invalid
		}
		return c.optional(elem, node)
	case syntax.NodeResultType:
		value := c.info.Types.Tuple([]types.Type{})
		if n.A != 0 {
			value = c.typeExpr(n.A)
		}
		err := c.typeExpr(n.B)
		if value == types.Invalid || err == types.Invalid {
			return types.Invalid
		}
		if n.A != 0 && c.inPlaceOf == 0 && !c.distinct(value, err, n.A, n.B) {
			return types.Invalid
		}
		if n.A == 0 && c.inPlaceOf == 0 && !c.errorHandled(err, n.B) {
			return types.Invalid
		}
		return c.result(value, err, node)
	case syntax.NodeInterfaceType:
		return c.interfaceType(node)
	case syntax.NodeInstance:
		if obj, ok := c.generic(n.A); ok {
			args := []int32{}
			for i := 0; i < c.tree.ListLen(n.B); i++ {
				args = append(args, c.tree.ListAt(n.B, i))
			}
			return c.instance(node, obj, args)
		}
		if c.nothingNamed(n.A) {
			return types.Invalid
		}
		args := []int32{}
		for i := 0; i < c.tree.ListLen(n.B); i++ {
			args = append(args, c.tree.ListAt(n.B, i))
		}
		if g, ok := c.genericOf(n.A); ok {
			if c.namesGenericType(n.A) {
				return c.instanceType(node, g, args)
			}
			if !c.typeArgs(g, node, args) {
				return types.Invalid
			}
		} else if c.takesNone(node, args) {
			return types.Invalid
		}
		if c.valueWithList(node) {
			return types.Invalid
		}
		c.notYet(source.Span{Start: c.span(n.A).End, End: n.Span.End}, "type arguments", []string{})
		return types.Invalid
	case syntax.NodeIndex:
		// `unsafe.Ptr[T]` where an expression was read, as in `unsafe.Ptr[T](p)`.
		if obj, ok := c.generic(n.A); ok {
			return c.instance(node, obj, []int32{n.B})
		}
		if c.namesLeftOut(n.A) || c.namesType(n.A) {
			g, ok := c.genericOf(n.A)
			if ok && c.namesGenericType(n.A) {
				return c.instanceType(node, g, []int32{n.B})
			}
			if ok && !c.typeArgs(g, node, []int32{n.B}) {
				return types.Invalid
			}
			if !ok && c.takesNone(node, []int32{n.B}) {
				return types.Invalid
			}
			c.argsNotYet(node)
			return types.Invalid
		}
		if c.nothingNamed(n.A) {
			return types.Invalid
		}
	case syntax.NodePointerType:
		// What a pointer owns lives on the heap, so a type may hold itself behind one.
		c.indirect++
		elem := c.typeExpr(n.A)
		c.indirect--
		if elem == types.Invalid {
			return types.Invalid
		}
		return c.info.Types.Pointer(elem)
	case syntax.NodeChanType:
		return c.chanType(node)
	case syntax.NodeSharedType:
		return c.sharedType(n.A)
	case syntax.NodeCall:
		// `shared (T)`, where an expression was read.
		if c.sharedCallee(n.A) && c.tree.ListLen(n.B) == 1 && n.Flag&syntax.FlagVariadic == 0 {
			return c.sharedType(c.tree.ListAt(n.B, 0))
		}
	case syntax.NodeBinary:
		// `shared *T`, where an expression was read, with the marks of `shared *T?`.
		if n.Op == syntax.Mul && c.sharedCallee(n.A) {
			inner, marks := n.B, []int32{}
			for c.tree.Node(inner).Kind == syntax.NodeOptionalType {
				marks = append(marks, inner)
				inner = c.tree.Node(inner).A
			}
			return c.sharedPointer(inner, marks)
		}
	case syntax.NodeFuncType:
		return c.funcType(node)
	case syntax.NodeUnary:
		// Where an expression is read, as between the brackets of `F[*T](x)`, the
		// parser takes `*T` and `! E` for operations. Read as types they are the
		// pointer type and the result type without a value.
		switch n.Op {
		case syntax.Mul:
			// `*T?` is the optional of a pointer where a type is read, and the star
			// of `T?` where an expression is: the marks are taken off, and put back
			// around the pointer.
			inner, marks := n.A, []int32{}
			for c.tree.Node(inner).Kind == syntax.NodeOptionalType {
				marks = append(marks, inner)
				inner = c.tree.Node(inner).A
			}
			c.indirect++
			elem := c.typeExpr(inner)
			c.indirect--
			if elem == types.Invalid {
				return types.Invalid
			}
			t := c.info.Types.Pointer(elem)
			for i := len(marks) - 1; i >= 0 && t != types.Invalid; i-- {
				t = c.optional(t, marks[i])
			}
			return t
		case syntax.Not:
			err := c.typeExpr(n.A)
			if err == types.Invalid || !c.errorHandled(err, n.A) {
				return types.Invalid
			}
			return c.result(c.info.Types.Tuple([]types.Type{}), err, node)
		}
	case syntax.NodeTilde:
		// A term is read by the code that reads constraints; here a type is expected.
		c.report(diag.Diagnostic{
			Code:    diag.BadConstraint,
			Message: "`" + c.text(node) + "` is a term of a constraint, not a type",
			Primary: diag.Label{Span: c.span(node), Text: "a type is expected here"},
			Notes:   []string{"`~T` stands for every type whose underlying type is `T`; it is written in an interface that is used as a constraint, and in the constraint of a type parameter"},
		})
		return types.Invalid
	}
	c.report(diag.Diagnostic{
		Code:    diag.NotAType,
		Message: "`" + c.text(node) + "` is not a type",
		Primary: diag.Label{Span: c.span(node), Text: "a type is expected here"},
	})
	return types.Invalid
}

// resolveNamed makes sure the underlying type of a named type is known, when a check
// needs to look inside it.
func (c *checker) resolveNamed(t types.Type) {
	if c.info.Types.Kind(t) != types.KindNamed {
		return
	}
	spec := c.info.Types.Decl(t)
	obj := c.info.Ref[c.tree.Node(spec).A]
	if obj != 0 && c.info.Objects[obj].state == unresolved {
		c.resolve(obj)
	}
}

func (c *checker) structType(node int32) types.Type {
	n := c.tree.Node(node)
	fields := []types.Field{}
	first := map[string]int32{}
	valid := true
	view := n.Flag&syntax.FlagView != 0
	for i := 0; i < c.tree.ListLen(n.A); i++ {
		f := c.tree.Node(c.tree.ListAt(n.A, i))
		embedded := f.Flag&syntax.FlagEmbedded != 0
		c.fieldType, c.embeds = f.B, 0
		if embedded {
			c.fieldType, c.embeds = 0, f.B
		}
		t := c.typeExpr(f.B)
		c.fieldType, c.embeds = 0, 0
		if t == types.Invalid {
			valid = false
		}
		if view && !c.viewField(c.tree.ListAt(n.A, i), t) {
			valid = false
			continue
		}
		idents := []int32{}
		if embedded {
			// A type with type arguments gives the field the name of the type alone.
			named := c.strip(f.B)
			if c.tree.Node(named).Kind == syntax.NodeInstance {
				named = c.strip(c.tree.Node(named).A)
			}
			idents = append(idents, named)
		}
		if embedded && c.info.Types.IsParam(t) {
			name := c.typeName(t)
			d := diag.Diagnostic{
				Code:    diag.EmbeddedParam,
				Message: "the type parameter `" + name + "` is embedded in a struct",
				Primary: diag.Label{Span: c.span(f.B), Text: "an embedded field gives the struct the fields and methods of its type"},
				Notes:   []string{"which fields and methods `" + name + "` has is known for each use of the declaration, and the struct is checked once: no field is reached through a type parameter"},
				Help:    []string{"give the field a name, as in `value " + name + "`, and call the methods of the constraint through it"},
			}
			if label, ok := c.declaredParam(t); ok {
				d.Related = append(d.Related, label)
			}
			c.report(d)
			valid = false
			continue
		}
		if embedded && t != types.Invalid {
			// Asked for an embedded field alone: the type of another one need not be
			// known yet.
			if is, _ := c.isInterface(t); is {
				name := bare(c.tree.Name(idents[0]))
				c.notYet(f.Span, "structs that embed an interface", []string{"give the field a name, as in `" + strings.ToLower(name[:1]) + name[1:] + " " + c.text(f.B) + "`, and call the methods through it"})
				valid = false
				continue
			}
		}
		for k := 0; k < c.tree.ListLen(f.A); k++ {
			idents = append(idents, c.tree.ListAt(f.A, k))
		}
		for _, ident := range idents {
			// An embedded field is named after its type, without the package.
			name := bare(c.tree.Name(ident))
			if name == "" {
				// The type is a name of another package that was refused there.
				valid = false
				continue
			}
			if before, dup := first[name]; dup && name != "_" {
				c.report(diag.Diagnostic{
					Code:    diag.Redeclared,
					Message: "field `" + name + "` is declared twice",
					Primary: diag.Label{Span: c.span(ident), Text: "declared again here"},
					Related: []diag.Label{{Span: c.span(before), Text: "first declared here"}},
					Notes:   []string{"a struct can have only one field of each name; an embedded field is named after its type"},
				})
				valid = false
				continue
			}
			first[name] = ident
			field := types.Field{Name: name, Type: t, Embedded: embedded, Pkg: c.at}
			if view {
				field.By, field.Sink = t, f.Flag&syntax.FlagSink != 0
			}
			fields = append(fields, field)
		}
	}
	if !valid {
		return types.Invalid
	}
	if view {
		return c.info.Types.ViewStruct(fields)
	}
	return c.info.Types.Struct(fields)
}

// arrayLength evaluates the length of an array type.
func (c *checker) arrayLength(node int32) (int64, bool) {
	x := c.expr(node)
	if x.mode == modeInvalid {
		return 0, false
	}
	if c.enumAsNumber(x, node, diag.InvalidArrayLength, "the length of an array") {
		return 0, false
	}
	bad := func(label string, note string) (int64, bool) {
		d := diag.Diagnostic{
			Code:    diag.InvalidArrayLength,
			Message: "the length of an array must be a constant integer that is not negative",
			Primary: diag.Label{Span: c.span(node), Text: label},
		}
		if note != "" {
			d.Notes = []string{note}
		}
		c.unsizedIn(&d, node)
		c.report(d)
		return 0, false
	}
	if x.mode != modeConst {
		c.single(&x)
		if x.mode == modeInvalid {
			return 0, false
		}
		return bad("this is computed when the program runs", "an array has the same length for its whole life; for a length that is known only when the program runs, use a slice: `make([]T, n)`")
	}
	if x.val.Kind != constant.Integer && x.val.Kind != constant.Float {
		return bad("this is a constant of type `"+c.typeName(x.typ)+"`", "")
	}
	length, whole := constant.ToInt(x.val)
	switch {
	case !whole:
		return bad("`"+x.val.String()+"` is not a whole number", "")
	case length.Sign() < 0:
		return bad("`"+length.String()+"` is negative", "")
	case !length.Fits(31, false):
		return bad("`"+length.String()+"` is too large for an array", "")
	}
	if c.info.Types.IsUntyped(x.typ) {
		c.convertUntyped(&x, types.Int)
	}
	return int64(length.Uint64()), true
}

// ---- Function bodies

// bodies checks the body of every function.
func (c *checker) bodies() {
	for fi := int32(0); fi < int32(len(c.info.Funcs)); fi++ {
		f := c.info.Funcs[fi]
		if f.Abstract || f.Lit || f.Extern || f.Of != 0 || f.dropped || (f.Sig == types.Invalid && c.info.Objects[f.Object].state != resolved) {
			// An instance has the body of its template, which is checked once.
			continue
		}
		decl := c.tree.Node(f.Decl)
		c.fn = fi
		c.leftLocal = map[string]bool{}
		c.depends = f.Object
		c.enterFile(f.File)
		c.current = c.home()
		template := c.openTypeParams(fi)
		c.tmpl = 0
		if template {
			c.tmpl = fi + 1
		}
		c.open()
		if f.Recv != 0 {
			c.declare(f.Recv)
			c.names(c.info.Objects[f.Recv].Type)
		}
		for _, p := range f.Params {
			c.declare(p)
			c.names(c.info.Objects[p].Type)
		}
		for _, r := range f.Results {
			c.declare(r)
			c.names(c.info.Objects[r].Type)
		}
		c.targets = []target{}
		c.labels = []label{}
		c.copyRecv, c.recvWrite, c.recvCall, c.recvFrom, c.recvKept = c.copyReceiver(fi), 0, 0, 0, false
		c.recvReads, c.recvSpared, c.loopFrom = []int32{}, []int32{}, 0
		c.collectLabels(decl.C)
		c.stmtList(c.tree.Node(decl.C).A)
		c.ends(fi)
		c.copyChanged(fi)
		c.copyRecv = 0
		c.closeScope()
		if template {
			c.closeTypeParams()
		}
		c.tmpl = 0
	}
	c.fn = -1
	c.depends = 0
	c.checkValueUses()
	c.enterFile(c.firstFile(c.goal))
	c.current = c.pkg
}

// ends checks the end of the body of a function: a function with results returns on
// every path, and every label is used.
func (c *checker) ends(fi int32) {
	f := c.info.Funcs[fi]
	decl := c.tree.Node(f.Decl)
	name := "function `" + f.Name + "`"
	short := "`" + f.Name + "`"
	if f.Lit {
		name, short = "this function literal", "the literal"
	}
	if len(f.Results) > 0 && !c.terminates(decl.C) {
		end := c.span(decl.C).End
		first, last := c.tree.Node(decl.B).B, c.tree.Node(decl.B).B
		results := source.Span{
			Start: c.span(c.tree.ListAt(first, 0)).Start,
			End:   c.span(c.tree.ListAt(last, c.tree.ListLen(last)-1)).End,
		}
		d := diag.Diagnostic{
			Code:    diag.MissingReturn,
			Message: name + " can reach its end without returning a value",
			Primary: diag.Label{Span: source.Span{Start: end - 1, End: end}, Text: "the function ends here"},
			Related: []diag.Label{{Span: results, Text: short + " promises to return a value"}},
			Help:    []string{"end every path through the function with a `return`"},
		}
		if list := c.tree.Node(decl.C).A; c.tree.ListLen(list) > 0 {
			// A type switch on an interface value cannot name every type.
			last := c.tree.ListAt(list, c.tree.ListLen(list)-1)
			if c.tree.Node(last).Kind == syntax.NodeTypeSwitch && c.info.Aux[last] == 0 {
				d.Related = append(d.Related, diag.Label{Span: source.Span{Start: c.span(last).Start, End: c.span(last).Start + len("switch")}, Text: "when no case matches, this switch does nothing"})
				d.Notes = []string{"only a type switch over a union can cover every type; an interface value may hold a type that no case names"}
				d.Help = []string{"add a `default:` case that returns, or a `return` after the switch"}
			}
		}
		c.report(d)
	}
	for _, l := range c.labels {
		if !l.used {
			c.report(diag.Diagnostic{
				Code:    diag.UnusedLabel,
				Message: "label `" + l.name + "` is never used",
				Primary: diag.Label{Span: c.span(l.ident), Text: "no `break` or `continue` names this label"},
				Fixes:   []diag.Fix{{Span: c.labelSpan(l.ident), Replacement: "", Text: "remove the label"}},
			})
		}
	}
}

// labelSpan returns what a fix removes to remove a label: the label and its colon,
// and the whole line when the label stands alone on it.
func (c *checker) labelSpan(ident int32) source.Span {
	span := c.span(ident)
	text := c.tree.File.Text
	start, end := span.Start, span.End
	for end < len(text) && (text[end] == ' ' || text[end] == '\t') {
		end++
	}
	if end < len(text) && text[end] == ':' {
		end++
	}
	for end < len(text) && (text[end] == ' ' || text[end] == '\t') {
		end++
	}
	for start > 0 && (text[start-1] == ' ' || text[start-1] == '\t') {
		start--
	}
	if (start == 0 || text[start-1] == '\n') && end < len(text) && text[end] == '\n' {
		return source.Span{Start: start, End: end + 1}
	}
	return source.Span{Start: span.Start, End: end}
}

// keptToBeFreed reports whether a variable that nothing reads is there for what happens
// when it dies: it owns a value of a type with a cleanup method, in the variable
// itself. Such a variable counts as used by its declaration, since the end of its
// scope runs code the program asked for. A borrow or a window owns nothing.
//
// In a function with type parameters the question is asked for every type they stand
// for: a variable of type `T` is kept to be freed only when every such type has a
// cleanup method, and for any other `T` it is the variable that nothing reads.
func (c *checker) keptToBeFreed(o Object) bool {
	T := &c.info.Types
	if o.Borrow || o.Window {
		return false
	}
	t := o.Type
	if c.tmpl != 0 && T.Mentions(t) {
		params := c.info.Funcs[c.tmpl-1].TParams
		plain := []types.Type{}
		for _, p := range params {
			// A type that holds nothing to free stands in, unless the constraint
			// lists only types that do.
			in := types.Type(types.Int)
			if set, known := T.StandsFor(p); known {
				every := true
				for _, each := range set {
					every = every && T.HoldsCleanup(each)
				}
				if every {
					in = set[0]
				}
			}
			plain = append(plain, in)
		}
		t = T.Subst(t, params, plain)
	}
	return T.HoldsCleanup(t)
}

// closeScope leaves the current scope and reports the local variables it declared
// that nothing reads.
func (c *checker) closeScope() {
	names := c.scopes[c.current].names
	for _, name := range sortedNames(names) {
		o := c.info.Objects[names[name]]
		if o.Kind != ObjVar || (o.Param && !o.Loop) || o.Result || o.Used || o.Type == types.Invalid {
			continue
		}
		if c.keptToBeFreed(o) {
			continue
		}
		if c.copyWritten(o) {
			continue
		}
		c.report(diag.Diagnostic{
			Code:    diag.UnusedVariable,
			Message: "variable `" + o.Name + "` is declared and never used",
			Primary: diag.Label{Span: c.span(o.Ident), Text: "nothing reads `" + o.Name + "`"},
			Help:    []string{"remove the variable, or assign what it would hold to `_` if only the side effect is wanted"},
		})
	}
	c.close()
}

// copyWritten reports a local that is declared as a copy of another place, and that is only
// written, a part at a time: `p := ps[0]`, then `p.x = 5`. Whoever writes that means the place.
func (c *checker) copyWritten(o Object) bool {
	T := &c.info.Types
	if o.partAt == 0 || o.Borrow || o.Window || !T.IsCopy(o.Type) {
		return false
	}
	of, elements := int32(0), false
	for _, n := range c.tree.Nodes {
		if n.Kind == syntax.NodeAssign && n.Op == syntax.Define && c.tree.ListLen(n.A) == c.tree.ListLen(n.B) {
			for i := 0; i < c.tree.ListLen(n.A); i++ {
				if c.tree.ListAt(n.A, i) == o.Ident {
					of = c.tree.ListAt(n.B, i)
				}
			}
		} else if n.Kind == syntax.NodeRange && n.Op == syntax.Define && c.tree.ListLen(n.A) == 2 && c.tree.ListAt(n.A, 1) == o.Ident {
			of, elements = n.B, true
		}
	}
	if of == 0 || c.info.TypeOf[of] == types.Invalid {
		return false
	}
	switch k := c.tree.Node(c.bare(of)).Kind; k {
	case syntax.NodeIdent, syntax.NodeSelector, syntax.NodeIndex:
	default:
		return false
	}
	if k := T.Under(c.info.TypeOf[of]); elements && k != types.KindSlice && k != types.KindArray {
		return false
	}
	root := c.rootOf(of)
	if root == 0 || c.info.Objects[root].Kind != ObjVar {
		return false
	}
	name, place := "`"+o.Name+"`", "`"+c.text(of)+"`"
	made, whole := "a copy of "+place, place
	if elements {
		made, whole = "a copy of each element of "+place+" in turn", "the elements of "+place
	}
	d := diag.Diagnostic{
		Code:    diag.UnusedVariable,
		Message: "what is written to " + name + " is lost: it is " + made + ", and nothing reads it",
		Primary: diag.Label{Span: c.span(o.partAt), Text: "this changes the copy, and " + whole + pick(elements, " stay as they are", " stays as it is")},
		Related: []diag.Label{{Span: c.span(o.Ident), Text: name + " is declared here"}},
		Notes:   []string{c.a(o.Type) + " is copied where a variable is given one, as numbers are"},
	}
	if o.Func >= 0 && o.Func == c.info.Objects[root].Func && !c.sealed(root, of) || c.info.Objects[root].Mode == types.ModeInout && !c.sealed(root, of) {
		at := c.span(of).Start
		d.Fixes = []diag.Fix{{Span: source.Span{Start: at, End: at}, Replacement: "&", Text: "to change " + whole + ", borrow " + pick(elements, "them", "it") + " with `&`", Choice: true}}
	} else {
		d.Help = []string{"remove " + name + ", or read what was written to it"}
	}
	c.report(d)
	return true
}

// ---- Order of initialization

// initOrder puts the package variable declarations into the order they are
// initialized: each after the variables its value depends on, directly or through the
// functions it calls, and otherwise in the order they are written.
func (c *checker) initOrder() {
	// One step initializes one variable, or every variable of a declaration whose
	// values come from a single call. A step is known by its first object.
	steps := []int32{}
	owner := map[int32]int{} // the object of a step to its position
	for _, g := range c.info.Globals {
		names := c.tree.Node(g.Spec).A
		for k := 0; k < c.tree.ListLen(names); k++ {
			obj := c.info.Ref[c.tree.ListAt(names, k)]
			if c.stepOf(obj) == obj {
				owner[obj] = len(steps)
				steps = append(steps, obj)
			}
		}
	}
	// needs[i] lists the steps that step i depends on.
	needs := make([][]int, len(steps))
	for i, start := range steps {
		seen := map[int32]bool{start: true}
		queue := []int32{start}
		for at := 0; at < len(queue); at++ {
			obj := queue[at]
			for _, used := range c.uses[obj] {
				if c.info.Objects[used].Kind == ObjVar {
					if j, ok := owner[c.stepOf(used)]; ok {
						needs[i] = append(needs[i], j)
					}
					continue
				}
				if !seen[used] {
					seen[used] = true
					queue = append(queue, used)
				}
			}
		}
	}
	done := make([]bool, len(steps))
	order := []int32{}
	for len(order) < len(steps) {
		progress := false
		for i := range steps {
			if done[i] {
				continue
			}
			ready := true
			for _, j := range needs[i] {
				if !done[j] {
					ready = false
				}
			}
			if ready {
				done[i] = true
				order = append(order, steps[i])
				progress = true
				break
			}
		}
		if progress {
			continue
		}
		// What is left depends on itself. Report the first of it and go on in the
		// order written.
		for i := range steps {
			if !done[i] {
				c.initCycle(steps, needs, done, i)
				break
			}
		}
		for i := range steps {
			if !done[i] {
				done[i] = true
				order = append(order, steps[i])
			}
		}
	}
	globals := []Global{}
	for _, obj := range order {
		o := c.info.Objects[obj]
		g := Global{Spec: o.spec, Index: o.place, Pkg: o.Pkg}
		if c.joint(o.spec) {
			g.Index = -1
		}
		globals = append(globals, g)
	}
	c.info.Globals = globals
}

// joint reports whether the variables of a declaration get their values from one call,
// as in `var a, b = f()`, and so are initialized in one step.
func (c *checker) joint(spec int32) bool {
	n := c.tree.Node(spec)
	return c.tree.ListLen(n.A) > 1 && c.tree.ListLen(n.C) == 1
}

// stepOf returns the object that stands for the step of initialization a package
// variable belongs to: the variable itself, or the first variable of its declaration
// when one call gives all of them their values.
func (c *checker) stepOf(obj int32) int32 {
	o := c.info.Objects[obj]
	if c.joint(o.spec) {
		return obj - o.place
	}
	return obj
}

// initCycle reports package variables whose values depend on each other. It names
// every step of the circle, through variables and functions.
func (c *checker) initCycle(specs []int32, needs [][]int, done []bool, start int) {
	first := specs[start]
	c.from(c.info.Objects[first].Ident)
	// Find a way from the variable back to itself.
	rep := func(obj int32) int32 {
		if c.info.Objects[obj].Kind == ObjVar {
			return c.stepOf(obj)
		}
		return obj
	}
	from := map[int32]int32{}
	queue := []int32{first}
	closing := int32(0)
	for at := 0; at < len(queue) && closing == 0; at++ {
		obj := queue[at]
		for _, used := range c.uses[obj] {
			next := rep(used)
			if next == first {
				closing = obj
				break
			}
			if _, seen := from[next]; !seen {
				from[next] = obj
				queue = append(queue, next)
			}
		}
	}
	if closing == 0 {
		// The variable is not on a circle itself: it waits for one that is.
		for i := range specs {
			if !done[i] && i != start {
				for _, j := range needs[i] {
					if j == i {
						c.initCycle(specs, needs, done, i)
						return
					}
				}
			}
		}
		for i := range specs {
			if !done[i] && i != start {
				done[start] = true
				c.initCycle(specs, needs, done, i)
				return
			}
		}
		return
	}
	backward := []int32{closing}
	for backward[len(backward)-1] != first {
		backward = append(backward, from[backward[len(backward)-1]])
	}
	path := []int32{}
	for i := len(backward) - 1; i >= 0; i-- {
		path = append(path, backward[i])
	}
	step := func(i int) string {
		this, next := c.info.Objects[path[i]], c.info.Objects[path[(i+1)%len(path)]]
		if t, cleaned := c.cleanupUse[edge{from: path[i], to: path[(i+1)%len(path)]}]; cleaned {
			// A value that dies, and the cleanup method the compiler calls for it.
			if this.Kind == ObjVar {
				return "to compute `" + this.Name + "`, a `" + c.typeName(t) + "` may be cleaned up, which runs its `cleanup` method"
			}
			return "a `" + c.typeName(t) + "` may be cleaned up in `" + this.Name + "`, which runs its `cleanup` method"
		}
		if c.indirectUse[edge{from: path[i], to: path[(i+1)%len(path)]}] {
			// A call through an interface, which may find this method.
			if this.Kind == ObjVar {
				return "to compute `" + this.Name + "`, a method is called through an interface, and it may be `" + next.Name + "`"
			}
			return "`" + this.Name + "` calls a method through an interface, and it may be `" + next.Name + "`"
		}
		if c.boundUse[edge{from: path[i], to: path[(i+1)%len(path)]}] {
			return "`" + this.Name + "` may call `" + next.Name + "`, which the constraint of a type parameter asks for"
		}
		switch {
		case this.Kind == ObjVar && next.Kind == ObjVar && path[i] == path[(i+1)%len(path)]:
			return "`" + this.Name + "` is read to compute its own value"
		case this.Kind == ObjVar && next.Kind == ObjVar:
			return "to compute `" + this.Name + "`, `" + next.Name + "` is needed"
		case this.Kind == ObjVar:
			return "to compute `" + this.Name + "`, `" + next.Name + "` is called"
		case next.Kind == ObjVar:
			return "`" + this.Name + "` reads `" + next.Name + "`"
		}
		return "`" + this.Name + "` calls `" + next.Name + "`"
	}
	name := c.info.Objects[first].Name
	d := diag.Diagnostic{
		Code:    diag.InitCycle,
		Message: "the value of `" + name + "` depends on itself",
		Primary: diag.Label{Span: c.span(c.info.Objects[first].Ident), Text: step(0)},
		Notes:   []string{"a package variable is initialized after the variables its value uses, directly or through the functions it calls; here that order has no start"},
	}
	for i := 1; i < len(path); i++ {
		d.Related = append(d.Related, diag.Label{Span: c.span(c.info.Objects[path[i]].Ident), Text: step(i)})
	}
	c.report(d)
}

// directed notes what the directives above the declaration of a function say of it.
func (c *checker) directed(f *Func, decl int32) {
	for _, directive := range c.tree.DirectivesOf(decl) {
		switch directive.Name {
		case "nopreempt":
			f.NoPreempt = true
		case "nopanic":
			f.NoPanic = true
		case "starts":
			f.Starts = true
		case "waits":
			f.Waiting = true
		case "support":
			f.Support = directive.Arg
		case "unwinds":
			f.Unwinds = true
		}
	}
	if f.Extern || f.Called {
		f.Symbol, _ = c.symbolOf(decl)
	}
}
