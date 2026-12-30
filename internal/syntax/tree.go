package syntax

import (
	"strings"

	"github.com/comeback-lang/comeback/internal/intern"
	"github.com/comeback-lang/comeback/internal/source"
)

// NodeKind identifies a node of the syntax tree.
type NodeKind uint8

// The node kinds. What the fields A to D of each kind hold is recorded once, in layout.
const (
	NodeNone NodeKind = iota // index 0 of every tree: stands for "no node"
	NodeBad                  // a construct that could not be parsed and was reported
	NodeFile

	// Declarations.
	// A function or, with a receiver, a method. Flag: FlagUnsafe for `unsafe func`, which
	// only an `unsafe` block may call; FlagExtern for `extern func`, a function of C,
	// or with a body one that C calls, which has no receiver; FlagBlocking with it for
	// `extern blocking func`.
	NodeFuncDecl
	NodeReceiver  // Flag: FlagInout or FlagSink for those modes, FlagVar for `inout var`
	NodeSignature // Flag: FlagVariadic for one of C that ends in `...` alone; parameters and results; the error type of `T ! E`, when there is one; the type parameters of a function or method that has them; the `from` clause, when there is one
	NodeParam     // names that share one type; Flag: FlagVariadic, FlagInout or FlagSink for those modes, FlagVar for `inout var`; the `from` clause of a result that has one of its own
	NodeFrom      // the `from` clause of a signature: the names of the parameters that the result borrows from, or selectors that name fields in them
	NodeConstDecl // Flag: FlagGrouped when written with parentheses
	NodeConstSpec
	NodeVarDecl
	NodeVarSpec
	NodeTypeDecl
	NodeTypeSpec // Flag: FlagAlias for `type A = B`; the type parameters of a generic type
	// An import declaration and one line of it. The name of a spec is absent, an
	// identifier, or `_` for a package that is imported for its initialization only.
	// Flag of a spec: FlagDot for `import . "p"`, which is parsed so that it can be
	// refused with a message of its own.
	NodeImportDecl // Flag: FlagGrouped when written with parentheses
	NodeImportSpec

	// Types. A type name is a NodeIdent.
	NodeArrayType // Flag: FlagEllipsis for `[...]T`, which has no length node
	NodeSliceType
	NodeMapType
	NodeStructType    // Flag: FlagView for `view struct`, which only a type declaration may hold
	NodeField         // Flag: FlagEmbedded for a field that is only a type name, FlagSink for a field of a `view struct` that is marked `sink`
	NodeOptionalType  // `T?`
	NodeResultType    // `T ! E`; the value is absent for `! E`
	NodeInterfaceType // its elements are NodeMethodSpec and NodeUnion
	NodeMethodSpec    // a method an interface asks for; Flag: FlagInout or FlagSink for the mode of its receiver, FlagVar for `inout var`
	NodeUnion         // `A | B | C` in an interface; also one type alone, embedded or a single member
	NodePointerType   // `*T`
	NodeSharedType    // `shared T`
	NodeChanType      // `chan T`; Flag: FlagSends for `chan<- T`, FlagReceives for `<-chan T`
	NodeFuncType      // `func` and a signature; Flag: FlagMutating for `mutating func`, FlagOnce for `once func`
	NodeInstance      // a type name with type arguments, as in `unsafe.Ptr[int]`; in an expression, an operand with a list in brackets that is no index, as in `Pair[string, int]`
	NodeTypeParam     // names that share one constraint, in the list of type parameters of a declaration
	NodeTilde         // `~T`, a term of a constraint: every type whose underlying type is T
	// A closed enum, `enum U { ... }`, which only a type declaration may hold. The
	// underlying type is absent when it is left out. The members are NodeConstSpec, as
	// the lines of a `const` block are.
	NodeEnumType

	// Statements. Declarations are statements too.
	NodeBlock
	NodeExprStmt
	// NodeValues is a list of values, `a, b`, the last statement in the block of an `or`: one for
	// each of the values that the operand of the `or` would yield. It stands nowhere else, and a
	// block that ends in one value ends in a NodeExprStmt.
	NodeValues
	NodeAssign // Op: `=`, `:=` or an operator with assignment such as `+=`
	NodeIncDec // Op: `++` or `--`
	NodeIf
	// NodeFor is a `for` loop without `range`. With FlagLoop it was written
	// `for v := x { ... }`, the loop that runs while an optional holds a value, and the
	// parser made of it the loop that it is: `for { if v := x { ... } else { break } }`,
	// whose NodeIf has FlagLoop too. The block of the `else` and its `break` have the
	// span of the declaration.
	NodeFor
	// NodeRange is a `range` loop. Op: `:=`, `=`, or EOF when the loop has no variables.
	// D is the loop as a call, which is what a loop over a function is: a NodeCall of
	// what the loop ranges over, with one argument, a NodeFuncLit with FlagLoop whose
	// body is the body of the loop. The two nodes are reached from here only, and are
	// no children of the loop: they are read where the loop ranges over a function.
	NodeRange
	NodeSwitch     // D: the declaration of the value of a `switch` over cursors, which the checker writes
	NodeTypeSwitch // the guard is `x.(type)` or the short declaration `v := x.(type)`
	NodeCase       // Flag: FlagDefault for the default clause; the values of a type switch are types
	NodeReturn
	NodeBreak
	NodeContinue
	NodeFallthrough
	NodeLabeled
	NodeDefer   // the call is a NodeCall
	NodeGo      // the call is a NodeCall
	NodeGoValue // `go f()` where a value is needed: a channel that brings what the call returns
	NodeSend    // `ch <- v`
	NodeSelect  // its cases are NodeCommCase
	// NodeCommCase is one case of a `select`: the statement that sends or receives, which is a
	// NodeSend, a NodeExprStmt or a NodeAssign, and the statements that run when it was chosen.
	// Flag: FlagDefault for the default clause, which has no such statement.
	NodeCommCase
	// `unsafe { ... }`: a block in which the operations the compiler cannot check are
	// allowed.
	NodeUnsafe

	// Expressions.
	NodeIdent  // Name: the identifier
	NodeInt    // the literals keep their text in the node's span
	NodeFloat  //
	NodeRune   //
	NodeString //
	NodeParen
	NodeUnary  // Op: the operator; `&` for a borrow, `*` for what a pointer owns, `<-` for a receive
	NodeBinary // Op: the operator
	NodeCall   // also a conversion, when the callee is a type; Flag: FlagVariadic for `f(xs...)`
	NodeSelector
	NodeIndex
	NodeSlice
	NodeCompositeLit // A is 0 for an element whose type is left out
	NodeKeyValue
	// NodeOr is `x or return`, `x or { ... }` or `x or e { ... }`. The handler is a
	// NodeReturn or a NodeBlock. `x or break` and `x or continue` are `x or { break }` and
	// `x or { continue }`: the parser makes the block, which has the span of the keyword
	// (see Short).
	NodeOr
	NodeTypeAssert // `x.(T)`; the type is absent for the `x.(type)` of a type switch
	NodeFuncLit    // a function literal

	// NodePart is one of the values of a call that returns several, by its place among
	// them in B. The parser makes none. The checker writes `a, b := f(x)` as `a, b := p, q`,
	// with the two parts of the call, where the values borrow from an argument: each is
	// then what one value of its own would be. The call is a child of its first part.
	NodePart

	nodeKindCount
)

// Flags of a node. Each kind uses the ones named in its comment above.
const (
	FlagVariadic uint32 = 1 << iota
	FlagGrouped
	FlagAlias
	FlagEllipsis
	FlagEmbedded
	FlagDefault
	FlagInout
	FlagSink
	FlagVar // with FlagInout: `inout var`, a slice that is lent as the variable that owns it
	FlagDot // an import spec written with a dot in place of a name
	FlagUnsafe
	FlagExtern
	FlagMutating // a function type written `mutating func`
	FlagLoop     // a node that the parser made of a loop: see NodeFor and NodeRange
	// FlagView is set for a `view struct`, and for a name in a `from` clause that is written
	// with `&`: the result then borrows the parameter itself, also where that is a view.
	FlagView
	FlagOnce     // a function type written `once func`
	FlagSends    // a channel type written `chan<- T`
	FlagReceives // a channel type written `<-chan T`
	FlagBlocking // with FlagExtern: `extern blocking func`, a function of C that may wait
)

// Node is one node of the syntax tree. Nodes refer to each other by index, never by
// pointer, and every node keeps the exact span of the source it was parsed from.
type Node struct {
	Kind NodeKind
	Op   Kind // the operator of the kinds that have one
	Flag uint32
	Span source.Span
	Name int32 // id of an identifier in Tree.Names
	A    int32
	B    int32
	C    int32
	D    int32
	E    int32
}

// layout says what the fields A to E of a node kind hold. Each entry is empty, or a
// letter, a colon and a label: n for a node (0 when it is absent), l for a list.
func layout(kind NodeKind) [5]string {
	switch kind {
	case NodeFile, NodeBlock:
		return [5]string{"l:"}
	case NodeFuncDecl:
		return [5]string{"n:name", "n:signature", "n:body", "n:receiver"}
	case NodeReceiver:
		return [5]string{"n:name", "n:type"}
	case NodeSignature:
		return [5]string{"l:parameters", "l:results", "n:error", "l:typeparams", "n:from"}
	case NodeFrom:
		return [5]string{"l:names"}
	case NodeTypeParam:
		return [5]string{"l:names", "n:constraint"}
	case NodeTilde:
		return [5]string{"n:type"}
	case NodeOptionalType, NodePointerType, NodeSharedType, NodeChanType:
		return [5]string{"n:element"}
	case NodeInstance:
		return [5]string{"n:type", "l:arguments"}
	case NodeUnsafe:
		return [5]string{"n:body"}
	case NodeFuncType:
		// The signature and the body stand where a function declaration has them.
		return [5]string{"", "n:signature"}
	case NodeFuncLit:
		return [5]string{"", "n:signature", "n:body"}
	case NodePart:
		return [5]string{"n:call"}
	case NodeResultType:
		return [5]string{"n:value", "n:error"}
	case NodeInterfaceType, NodeUnion:
		return [5]string{"l:"}
	case NodeMethodSpec:
		return [5]string{"n:name", "n:signature"}
	case NodeTypeSwitch:
		return [5]string{"n:init", "n:guard", "l:cases"}
	case NodeOr:
		return [5]string{"n:operand", "n:name", "n:handler"}
	case NodeTypeAssert:
		return [5]string{"n:operand", "n:type"}
	case NodeParam:
		return [5]string{"l:names", "n:type", "n:from"}
	case NodeField:
		return [5]string{"l:names", "n:type"}
	case NodeConstDecl, NodeVarDecl, NodeTypeDecl, NodeStructType, NodeReturn, NodeImportDecl, NodeValues:
		return [5]string{"l:"}
	case NodeImportSpec:
		return [5]string{"n:name", "n:path"}
	case NodeConstSpec, NodeVarSpec:
		return [5]string{"l:names", "n:type", "l:values"}
	case NodeTypeSpec:
		return [5]string{"n:name", "n:type", "l:typeparams"}
	case NodeEnumType:
		return [5]string{"n:underlying", "l:members"}
	case NodeArrayType:
		return [5]string{"n:length", "n:element"}
	case NodeSliceType:
		return [5]string{"n:element"}
	case NodeMapType:
		return [5]string{"n:key", "n:value"}
	case NodeExprStmt, NodeParen, NodeUnary, NodeIncDec, NodeDefer, NodeGo, NodeGoValue:
		return [5]string{"n:"}
	case NodeAssign:
		return [5]string{"l:left", "l:right"}
	case NodeIf:
		return [5]string{"n:init", "n:condition", "n:then", "n:else"}
	case NodeFor:
		return [5]string{"n:init", "n:condition", "n:post", "n:body"}
	case NodeRange:
		return [5]string{"l:variables", "n:over", "n:body"}
	case NodeSwitch:
		return [5]string{"n:init", "n:tag", "l:cases", "n:value"}
	case NodeCase:
		return [5]string{"l:values", "l:body"}
	case NodeSend:
		return [5]string{"n:channel", "n:value"}
	case NodeSelect:
		return [5]string{"l:cases"}
	case NodeCommCase:
		return [5]string{"n:operation", "l:body"}
	case NodeBreak, NodeContinue:
		return [5]string{"n:label"}
	case NodeLabeled:
		return [5]string{"n:label", "n:statement"}
	case NodeBinary:
		return [5]string{"n:", "n:"}
	case NodeCall:
		return [5]string{"n:function", "l:arguments"}
	case NodeSelector:
		return [5]string{"n:operand", "n:name"}
	case NodeIndex:
		return [5]string{"n:operand", "n:index"}
	case NodeSlice:
		return [5]string{"n:operand", "n:low", "n:high"}
	case NodeCompositeLit:
		return [5]string{"n:type", "l:elements"}
	case NodeKeyValue:
		return [5]string{"n:key", "n:value"}
	}
	return [5]string{}
}

var nodeKindNames = [nodeKindCount]string{
	NodeNone: "None", NodeBad: "Bad", NodeFile: "File",
	NodeFuncDecl: "FuncDecl", NodeReceiver: "Receiver", NodeSignature: "Signature", NodeParam: "Param", NodeFrom: "From",
	NodeConstDecl: "ConstDecl", NodeConstSpec: "ConstSpec", NodeVarDecl: "VarDecl", NodeVarSpec: "VarSpec",
	NodeTypeDecl: "TypeDecl", NodeTypeSpec: "TypeSpec",
	NodeImportDecl: "ImportDecl", NodeImportSpec: "ImportSpec",
	NodeArrayType: "ArrayType", NodeSliceType: "SliceType", NodeMapType: "MapType",
	NodeStructType: "StructType", NodeField: "Field",
	NodeOptionalType: "OptionalType", NodeResultType: "ResultType", NodeInterfaceType: "InterfaceType",
	NodeMethodSpec: "MethodSpec", NodeUnion: "Union",
	NodePointerType: "PointerType", NodeSharedType: "SharedType", NodeFuncType: "FuncType", NodeInstance: "Instance",
	NodeChanType:  "ChanType",
	NodeTypeParam: "TypeParam", NodeTilde: "Tilde",
	NodeEnumType: "EnumType",
	NodeBlock:    "Block", NodeExprStmt: "ExprStmt", NodeValues: "Values", NodeAssign: "Assign", NodeIncDec: "IncDec",
	NodeIf: "If", NodeFor: "For", NodeRange: "Range", NodeSwitch: "Switch", NodeCase: "Case",
	NodeTypeSwitch: "TypeSwitch",
	NodeReturn:     "Return", NodeBreak: "Break", NodeContinue: "Continue",
	NodeFallthrough: "Fallthrough", NodeLabeled: "Labeled", NodeDefer: "Defer", NodeGo: "Go", NodeGoValue: "GoValue", NodeUnsafe: "Unsafe",
	NodeSend: "Send", NodeSelect: "Select", NodeCommCase: "CommCase",
	NodeIdent: "Ident", NodeInt: "Int", NodeFloat: "Float", NodeRune: "Rune", NodeString: "String",
	NodeParen: "Paren", NodeUnary: "Unary", NodeBinary: "Binary", NodeCall: "Call",
	NodeSelector: "Selector", NodeIndex: "Index", NodeSlice: "Slice",
	NodeCompositeLit: "CompositeLit", NodeKeyValue: "KeyValue",
	NodeOr: "Or", NodeTypeAssert: "TypeAssert", NodeFuncLit: "FuncLit",
	NodePart: "Part",
}

// String returns the name of a node kind, as the tree dump prints it.
func (k NodeKind) String() string {
	if k < nodeKindCount {
		return nodeKindNames[k]
	}
	return "Unknown"
}

// FileRoot is one file of a build in the tree.
type FileRoot struct {
	Root    int32 // the NodeFile
	Package int32 // the NodeIdent of the package clause, or 0 if the file has none
}

// Tree is the syntax tree of a build: of one file, or of every file of a program. All
// its nodes live in one slice, so that the index of a node names a node of the program.
type Tree struct {
	File  source.File
	Nodes []Node
	Lists []int32 // child lists: a length followed by that many node indices
	Names intern.Table
	// Files has the files of the build, in the order of the parts of File. Root and
	// Package are those of the first one, which is the only one in a build of one file.
	Files   []FileRoot
	Root    int32 // the NodeFile
	Package int32 // the NodeIdent of the package clause, or 0 if the file has none
	// Broken is set when some part of the file was not parsed. Checks that reason about
	// the whole file, such as whether a name is declared, must then stay silent: the
	// declaration they miss may be in the part that was lost.
	Broken bool
	// Marks says what the parser read some tokens as, where their kind alone does not
	// say: see Mark.
	Marks []Mark
	// Directives has the `//cb:` lines of the build that stand above a declaration, in
	// the order of the text.
	Directives []Directive
}

// Directive is a line comment that starts with `//cb:` and stands in the lines directly
// above a top level declaration: a word to the compiler about what stands there.
type Directive struct {
	Span source.Span // the whole comment
	Name string      // what follows `//cb:`, up to the first blank
	Arg  string      // what follows the name, for a directive that takes something
	Decl int32       // the declaration it stands above
}

// DirectivesOf returns the directives that stand above a declaration.
func (t Tree) DirectivesOf(decl int32) []Directive {
	above := []Directive{}
	for _, d := range t.Directives {
		if d.Decl == decl {
			above = append(above, d)
		}
	}
	return above
}

// Node returns the node at an index.
func (t Tree) Node(index int32) Node {
	return t.Nodes[index]
}

// ListLen returns the number of nodes in a child list.
func (t Tree) ListLen(list int32) int {
	return int(t.Lists[list])
}

// ListAt returns one node index of a child list.
func (t Tree) ListAt(list int32, i int) int32 {
	return t.Lists[int(list)+1+i]
}

// Text returns the source text of a node.
func (t Tree) Text(index int32) string {
	return t.File.Slice(t.Nodes[index].Span)
}

// Name returns the identifier a NodeIdent holds.
func (t Tree) Name(index int32) string {
	return t.Names.Name(t.Nodes[index].Name)
}

// Children returns the nodes directly below a node, in source order of their fields.
func (t Tree) Children(index int32) []int32 {
	n := t.Nodes[index]
	fields := [5]int32{n.A, n.B, n.C, n.D, n.E}
	children := []int32{}
	if n.Kind == NodePart && n.B != 0 {
		return children
	}
	for i, what := range layout(n.Kind) {
		switch {
		case strings.HasPrefix(what, "n:"):
			if fields[i] != 0 {
				children = append(children, fields[i])
			}
		case strings.HasPrefix(what, "l:"):
			for j := 0; j < t.ListLen(fields[i]); j++ {
				children = append(children, t.ListAt(fields[i], j))
			}
		}
	}
	return children
}

// Dump returns the tree as indented text, one node a line, for tests and debugging.
func Dump(t Tree) string {
	var b strings.Builder
	for _, file := range t.Files {
		dumpNode(&b, t, file.Root, 0, "")
	}
	return b.String()
}

// packageOf returns the package clause of the file that a NodeFile stands for.
func (t Tree) packageOf(root int32) int32 {
	for _, file := range t.Files {
		if file.Root == root {
			return file.Package
		}
	}
	return 0
}

// Short reports whether a NodeOr was written `x or break` or `x or continue`, with a label or
// without: the block that the parser made for it has no braces, and so the span of the statement in it.
func (t Tree) Short(or int32) bool {
	block := t.Nodes[t.Nodes[or].C]
	if block.Kind != NodeBlock || t.ListLen(block.A) != 1 {
		return false
	}
	return t.Nodes[t.ListAt(block.A, 0)].Span == block.Span
}

func dumpNode(b *strings.Builder, t Tree, index int32, depth int, label string) {
	n := t.Nodes[index]
	b.WriteString(strings.Repeat("  ", depth))
	if label != "" {
		b.WriteString(label + ": ")
	}
	b.WriteString(n.Kind.String())
	switch n.Kind {
	case NodeFile:
		if name := t.packageOf(index); name != 0 {
			b.WriteString(" package=" + t.Name(name))
		}
	case NodeIdent:
		b.WriteString(" " + t.Name(index))
	case NodeInt, NodeFloat, NodeRune, NodeString:
		b.WriteString(" " + t.Text(index))
	case NodeUnary, NodeBinary, NodeAssign, NodeIncDec:
		b.WriteString(" " + n.Op.String())
	case NodeRange:
		if n.Op != EOF {
			b.WriteString(" " + n.Op.String())
		}
	case NodeOr:
		if t.Short(index) {
			b.WriteString(" short")
		}
	}
	for _, flag := range []struct {
		bit  uint32
		text string
	}{
		{FlagVariadic, "variadic"}, {FlagGrouped, "grouped"}, {FlagAlias, "alias"},
		{FlagEllipsis, "ellipsis"}, {FlagEmbedded, "embedded"}, {FlagDefault, "default"},
		{FlagInout, "inout"}, {FlagSink, "sink"}, {FlagVar, "var"}, {FlagDot, "dot"},
		{FlagUnsafe, "unsafe"}, {FlagExtern, "extern"}, {FlagMutating, "mutating"}, {FlagLoop, "loop"},
		{FlagView, "view"}, {FlagOnce, "once"}, {FlagSends, "sends"}, {FlagReceives, "receives"},
		{FlagBlocking, "blocking"},
	} {
		if n.Flag&flag.bit != 0 {
			b.WriteString(" " + flag.text)
		}
	}
	for _, d := range t.DirectivesOf(index) {
		b.WriteString(" //cb:" + d.Name)
		if d.Arg != "" {
			b.WriteString(" " + d.Arg)
		}
	}
	b.WriteString("\n")
	fields := [5]int32{n.A, n.B, n.C, n.D, n.E}
	for i, what := range layout(n.Kind) {
		if what == "" {
			continue
		}
		name := what[2:]
		switch what[0] {
		case 'n':
			if fields[i] != 0 {
				dumpNode(b, t, fields[i], depth+1, name)
			}
		case 'l':
			count := t.ListLen(fields[i])
			if count == 0 {
				continue
			}
			inner := depth + 1
			if name != "" {
				b.WriteString(strings.Repeat("  ", depth+1) + name + ":\n")
				inner = depth + 2
			}
			for j := 0; j < count; j++ {
				dumpNode(b, t, t.ListAt(fields[i], j), inner, "")
			}
		}
	}
}
