// Package check verifies the meaning of a parsed file: that names are declared, that
// every expression has a type its use allows, that statements stand where they may, and
// that the file is a program cb can build. What it learns (the type and constant value
// of every expression, what every name refers to) is the input of the lowering pass.
//
// The checker reports every independent mistake it finds in one run. An expression
// whose type could not be found gets the invalid type, and nothing is said about what
// depends on it: one mistake, one message. It expects a tree that parsed cleanly.
package check

import (
	"sort"
	"strings"

	"github.com/comeback-lang/comeback/internal/constant"
	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/syntax"
	"github.com/comeback-lang/comeback/internal/types"
)

// ObjectKind says what a name stands for.
type ObjectKind uint8

// The kinds of object.
const (
	ObjNone ObjectKind = iota
	ObjConst
	ObjVar
	ObjType
	ObjFunc
	ObjBuiltin
)

// Builtin identifies a builtin function.
type Builtin uint8

// The builtin functions this version of the compiler implements.
const (
	BuiltinNone Builtin = iota
	BuiltinAppend
	BuiltinCap
	BuiltinClear
	BuiltinCopy
	BuiltinDelete
	BuiltinLen
	BuiltinMake
	BuiltinMax
	BuiltinMin
	BuiltinPanic
	BuiltinPrint
	BuiltinPrintln
)

var builtinNames = []string{
	BuiltinNone: "", BuiltinAppend: "append", BuiltinCap: "cap", BuiltinClear: "clear",
	BuiltinCopy: "copy", BuiltinDelete: "delete", BuiltinLen: "len", BuiltinMake: "make",
	BuiltinMax: "max", BuiltinMin: "min", BuiltinPanic: "panic", BuiltinPrint: "print",
	BuiltinPrintln: "println",
}

// Object is something a name refers to: a constant, a variable, a type, a function or
// a builtin. Objects live in Info.Objects and are referred to by index; index 0 is no
// object.
type Object struct {
	Kind    ObjectKind
	Name    string
	Type    types.Type     // of a constant or variable; the type an ObjType names; the signature of a function
	Value   constant.Value // ObjConst
	Ident   int32          // the identifier that declares it; 0 for a predeclared object
	Func    int32          // ObjFunc: its index in Info.Funcs. ObjVar: the function it is local to, or -1
	Builtin Builtin        // ObjBuiltin
	Param   bool           // a parameter or a receiver
	Result  bool           // a result of a function
	Mode    types.Mode     // of a receiver
	Window  bool           // a local declared from a slice expression: it covers part of another slice
	Used    bool           // a local variable whose value is read somewhere

	// For package level declarations, which are resolved when they are first needed.
	state uint8 // unresolved, resolving or resolved
	spec  int32 // the NodeConstSpec, NodeVarSpec or NodeTypeSpec
	from  int32 // a constant that repeats an earlier line: the spec it takes type and values from
	place int32 // a constant or variable: its position among the names of the spec
	iota  int64 // a constant: the value of iota on its line
}

const (
	unresolved uint8 = iota
	resolving
	resolved
)

// Func is a function or method of the file.
type Func struct {
	Decl     int32      // the NodeFuncDecl
	Object   int32      // its object; methods and init functions have one too, in no scope
	Name     string     // as written; a method's name without its type
	Method   bool       // declared with a receiver
	RecvType types.Type // the named type a method belongs to
	Recv     int32      // the object of the receiver, or 0
	Params   []int32    // the objects of the parameters, named or not
	Results  []int32    // the objects of the results, named or not
	Sig      types.Type // parameters (without the receiver) and results
}

// CallKind says what a call expression does.
type CallKind uint8

// The kinds of call.
const (
	CallNone       CallKind = iota // not checked, because of a mistake
	CallFunc                       // a function of the file
	CallMethod                     // a method; the selection is in Info.Sel of the callee
	CallBuiltin                    // a builtin
	CallConversion                 // T(x)
)

// Call is what the checker learned about one call expression.
type Call struct {
	Kind    CallKind
	Builtin Builtin
	Func    int32 // CallFunc and CallMethod: the index in Info.Funcs
	Spread  bool  // CallFunc and CallMethod: the one argument is a call whose results are the arguments
}

// Global is one step of package initialization.
type Global struct {
	Spec int32 // the NodeVarSpec
	// Index is the position in the declaration of the variable the step initializes, or
	// -1 when one call gives every variable of the declaration its value.
	Index int32
}

// Info is what the checker learned about a file, for the passes that follow. The slices
// TypeOf, ValueOf, Ref, Sel, Aux and Calls are indexed by syntax node.
type Info struct {
	Types   types.Table
	Objects []Object
	Funcs   []Func
	Inits   []int32 // the init functions, in the order they run: indices into Funcs
	Main    int32   // the index of main in Funcs, or -1
	// Globals holds the steps of package initialization, in the order they run.
	Globals []Global

	TypeOf  []types.Type     // the type of every expression and type node
	ValueOf []constant.Value // the value of every constant expression
	Ref     []int32          // NodeIdent: the object it declares or refers to
	Sel     []int32          // NodeSelector: its selection, an index into Selections; 0 for none
	// Aux holds one number for nodes that need it. An element of a struct literal that
	// names its field (the NodeKeyValue): the index of the field. A slice literal: its
	// length. `break` and `continue`: the statement they refer to. A slice expression:
	// 1 when it truncates its owner in place, as in `s = s[:n]`. The position of any
	// other element of a literal is not recorded: such an element may be a literal
	// itself, which needs the number for its own length.
	Aux        []int32
	Calls      []Call
	Selections []types.Selection
}

// operand is the result of checking one expression.
type operand struct {
	mode mode
	typ  types.Type
	val  constant.Value
	node int32
	// root is the variable at the bottom of a place: `p` for `p.items[i].name`. It is 0
	// when the operand is not a place inside a variable.
	root int32
	obj  int32 // modeBuiltin, modeFunc and modeMethod: the object
	// window is set for a slice expression on a slice or an array, for a variable
	// declared from one, and for a slice the caller lent: a value that refers to a
	// buffer something else owns. Such a value may be read and passed on as an
	// argument, and may not be kept or given away: the buffer may be an array of a
	// function that returns before the value is last used.
	window bool
	// lent is the parameter or receiver the value is, when it is a slice that the
	// caller lent for reading. It is 0 for the other windows.
	lent int32
}

type mode uint8

const (
	modeInvalid  mode = iota // a mistake was reported; say nothing more about this expression
	modeNoValue              // a call of a function without results
	modeType                 // a type
	modeConst                // a constant; val is set
	modeVar                  // a place that can be assigned to
	modeMapEntry             // m[k]: can be assigned to and updated in place
	modeValue                // a computed value
	modeBuiltin              // a builtin that is not called
	modeFunc                 // a function that is not called
	modeMethod               // a method that is not called: x.m
)

type scope struct {
	parent int32
	names  map[string]int32
}

// target records a statement that `break` or `continue` may refer to.
type target struct {
	node  int32 // the statement
	label string
	loop  bool // a `for` statement; otherwise a `switch`
}

type label struct {
	name  string
	ident int32
	used  bool
}

type checker struct {
	tree  syntax.Tree
	info  Info
	diags []diag.Diagnostic

	scopes   []scope
	universe int32
	pkg      int32
	current  int32 // the innermost scope

	// State of the function whose body is being checked.
	fn      int32 // index into info.Funcs, or -1 outside a function
	targets []target
	labels  []label
	// pending is the label of the statement about to be checked, or the empty string.
	pending string
	// broken holds the loops and switches that some `break` leaves.
	broken map[int32]bool
	// fallOK is the one `fallthrough` statement that stands where it may: the last
	// statement of the case clause being checked.
	fallOK int32
	// skipUse is an identifier on the left of an assignment: storing into a variable is
	// not a use of it.
	skipUse int32
	// appendFor is a call of append that is the whole right side of an assignment, and
	// appendTo the left side it is assigned to. appendStmt is a call of append that
	// stands as a statement.
	appendFor  int32
	appendTo   int32
	appendStmt int32

	// State of constant declarations.
	iota   int64
	iotaOK bool
	// indirect is above zero while the element type of a slice or map is resolved: a
	// type may refer to itself there.
	indirect int

	// Dependencies between package level declarations, for the order of initialization.
	// uses[i] lists the package variables and functions that object i refers to.
	uses    map[int32][]int32
	depends int32 // the object whose initializer or body is being checked, or 0
}

// Check checks a file.
func Check(tree syntax.Tree) (Info, []diag.Diagnostic) {
	c := checker{tree: tree, fn: -1, uses: map[int32][]int32{}, broken: map[int32]bool{}}
	n := len(tree.Nodes)
	c.info = Info{
		Types:      types.New(),
		Objects:    []Object{{}},
		Main:       -1,
		TypeOf:     make([]types.Type, n),
		ValueOf:    make([]constant.Value, n),
		Ref:        make([]int32, n),
		Sel:        make([]int32, n),
		Aux:        make([]int32, n),
		Calls:      make([]Call, n),
		Selections: []types.Selection{{}},
	}
	c.universe = c.push(-1)
	c.declareUniverse()
	c.pkg = c.push(c.universe)
	c.program()
	c.collect()
	c.resolveAll()
	c.bodies()
	c.initOrder()
	diag.Sort(c.diags)
	return c.info, c.diags
}

func (c *checker) report(d diag.Diagnostic) {
	c.diags = append(c.diags, d)
}

// ---- Scopes and objects

func (c *checker) push(parent int32) int32 {
	c.scopes = append(c.scopes, scope{parent: parent, names: map[string]int32{}})
	c.current = int32(len(c.scopes) - 1)
	return c.current
}

func (c *checker) open() {
	c.push(c.current)
}

func (c *checker) close() {
	c.current = c.scopes[c.current].parent
}

func (c *checker) add(o Object) int32 {
	c.info.Objects = append(c.info.Objects, o)
	return int32(len(c.info.Objects) - 1)
}

// lookup finds a name in the current scope and the scopes around it.
func (c *checker) lookup(name string) int32 {
	for s := c.current; s >= 0; s = c.scopes[s].parent {
		if obj, ok := c.scopes[s].names[name]; ok {
			return obj
		}
	}
	return 0
}

// what names the kind of an object in a message.
func (c *checker) what(obj int32) string {
	o := c.info.Objects[obj]
	switch o.Kind {
	case ObjConst:
		return "constant"
	case ObjVar:
		switch {
		case o.Param && o.Func >= 0 && c.info.Funcs[o.Func].Recv == obj:
			return "receiver"
		case o.Param:
			return "parameter"
		case o.Result:
			return "result"
		}
		return "variable"
	case ObjType:
		return "type"
	case ObjFunc:
		return "function"
	case ObjBuiltin:
		return "builtin"
	}
	return "name"
}

// declare puts an object into the current scope under its name. A name that the scope
// already holds is reported, and the first declaration stays. The blank name `_` is
// never put into a scope.
func (c *checker) declare(obj int32) bool {
	o := c.info.Objects[obj]
	if o.Ident != 0 {
		c.info.Ref[o.Ident] = obj
	}
	if o.Name == "_" || o.Name == "" {
		return true
	}
	if first, ok := c.scopes[c.current].names[o.Name]; ok {
		c.redeclared(o.Name, o.Ident, first)
		return false
	}
	c.scopes[c.current].names[o.Name] = obj
	return true
}

func (c *checker) redeclared(name string, ident int32, first int32) {
	d := diag.Diagnostic{
		Code:    diag.Redeclared,
		Message: "`" + name + "` is declared twice",
		Primary: diag.Label{Span: c.tree.Node(ident).Span, Text: "declared again here"},
	}
	where := "block"
	if c.current == c.pkg {
		where = "package"
	}
	if at := c.info.Objects[first].Ident; at != 0 {
		d.Related = []diag.Label{{Span: c.tree.Node(at).Span, Text: "first declared here"}}
	}
	d.Notes = []string{"a name can be declared only once in a " + where}
	d.Help = []string{"remove one of the two declarations, or give one a different name"}
	c.report(d)
}

// span returns the span of a node.
func (c *checker) span(node int32) source.Span {
	return c.tree.Node(node).Span
}

// text returns the source text of a node, for messages. Long text is cut.
func (c *checker) text(node int32) string {
	text := c.tree.Text(node)
	for i := 0; i < len(text); i++ {
		if text[i] == '\n' {
			return text[:i] + " ..."
		}
	}
	if len(text) > 40 {
		return text[:37] + "..."
	}
	return text
}

// typeName writes a type for a message.
func (c *checker) typeName(t types.Type) string {
	return c.info.Types.String(t)
}

// ---- The predeclared names

func (c *checker) declareUniverse() {
	basic := []struct {
		name string
		typ  types.Type
	}{
		{"bool", types.Bool}, {"byte", types.Uint8}, {"rune", types.Int32}, {"string", types.String},
		{"int", types.Int}, {"int8", types.Int8}, {"int16", types.Int16}, {"int32", types.Int32}, {"int64", types.Int64},
		{"uint", types.Uint}, {"uint8", types.Uint8}, {"uint16", types.Uint16}, {"uint32", types.Uint32},
		{"uint64", types.Uint64}, {"uintptr", types.Uintptr}, {"float32", types.Float32}, {"float64", types.Float64},
	}
	for _, b := range basic {
		c.declare(c.add(Object{Kind: ObjType, Name: b.name, Type: b.typ, state: resolved, Func: -1}))
	}
	c.declare(c.add(Object{Kind: ObjConst, Name: "true", Type: types.UntypedBool, Value: constant.MakeBool(true), state: resolved, Func: -1}))
	c.declare(c.add(Object{Kind: ObjConst, Name: "false", Type: types.UntypedBool, Value: constant.MakeBool(false), state: resolved, Func: -1}))
	for b := BuiltinAppend; b <= BuiltinPrintln; b++ {
		c.declare(c.add(Object{Kind: ObjBuiltin, Name: builtinNames[b], Builtin: b, state: resolved, Func: -1}))
	}
}

// later recognizes the names the language declares by itself but that this version of
// the compiler does not implement. A program that uses one is not misspelling anything.
func later(name string) (string, bool) {
	switch name {
	case "clone", "close", "complex", "imag", "new", "real", "recover", "replace", "shared", "swap", "take":
		return "builtin function", true
	case "any", "comparable", "complex64", "complex128", "error":
		return "predeclared type", true
	}
	return "", false
}

// program checks that the file is a program: package main.
func (c *checker) program() {
	if c.tree.Package == 0 {
		return
	}
	name := c.tree.Name(c.tree.Package)
	if name != "main" {
		pkg := c.tree.Node(c.tree.Package)
		c.report(diag.Diagnostic{
			Code:    diag.NotMainPackage,
			Message: "package `" + name + "` is not a program",
			Primary: diag.Label{Span: pkg.Span, Text: "a program is `package main`"},
			Notes:   []string{"cb builds and runs programs; a program is a package named `main` with a function `main`, where execution starts"},
			Fixes:   []diag.Fix{{Span: pkg.Span, Replacement: "main", Text: "name the package"}},
		})
	}
}

// ---- Names

// undefined reports a name that nothing declares.
func (c *checker) undefined(ident int32) {
	name := c.tree.Name(ident)
	span := c.span(ident)
	if name == "init" {
		c.report(diag.Diagnostic{
			Code:    diag.Undefined,
			Message: "`init` cannot be called or named",
			Primary: diag.Label{Span: span, Text: "`init` is not a name a program can use"},
			Notes:   []string{"the functions named `init` run by themselves, in the order they are written, before `main` starts"},
			Help:    []string{"put the code in a function with another name, and call that from `init` and from here"},
		})
		return
	}
	if kind, known := later(name); known {
		c.report(diag.Diagnostic{
			Code:    diag.NotImplemented,
			Message: "the " + kind + " `" + name + "` is not supported yet",
			Primary: diag.Label{Span: span, Text: "not supported by this version of cb"},
			Notes:   []string{"this is part of the comeback language, but this version of cb does not compile it yet"},
		})
		return
	}
	d := diag.Diagnostic{
		Code:    diag.Undefined,
		Message: "undefined name `" + name + "`",
		Primary: diag.Label{Span: span, Text: "nothing with this name is declared"},
	}
	switch {
	case name == "nil":
		d.Primary.Text = "comeback has no `nil`"
		d.Notes = []string{"in comeback a value that may be absent has an optional type, written `T?`, and the compiler checks every use of it"}
	case name == "iota":
		d.Message = "`iota` is used outside a constant declaration"
		d.Primary.Text = "`iota` has a value only inside `const`"
		d.Notes = []string{"`iota` is the number of the line within a `const` group, starting at 0"}
	case name == "fmt":
		d.Help = []string{"packages cannot be imported yet; to print a line, call the builtin `println`, as in `println(\"Hello\")`"}
	default:
		if similar, kind, found := c.similar(name); found {
			d.Fixes = []diag.Fix{{Span: span, Replacement: similar, Text: "a " + kind + " with a similar name exists"}}
			// The variable that was most likely meant is not also reported as unused:
			// one mistake, one message.
			if obj := c.lookup(similar); obj != 0 && c.info.Objects[obj].Kind == ObjVar {
				c.info.Objects[obj].Used = true
			}
		} else {
			d.Help = []string{"check the spelling, or declare a variable with this name before this line"}
			if text := c.tree.File.Text; int(span.End) < len(text) && text[span.End] == '(' {
				d.Help = []string{"check the spelling, or declare a function with this name"}
			}
		}
	}
	c.report(d)
}

// similar returns the visible name closest to a misspelled one, if one is close enough
// to be what the programmer most likely meant.
func (c *checker) similar(name string) (string, string, bool) {
	best, bestKind, bestDistance, found := "", "", 0, false
	seen := map[string]bool{}
	limit := min(len(name)/3+1, 3)
	for s := c.current; s >= 0; s = c.scopes[s].parent {
		// The names of a scope are compared in sorted order, so that the same program
		// always gets the same suggestion.
		for _, candidate := range sortedNames(c.scopes[s].names) {
			if seen[candidate] {
				continue
			}
			seen[candidate] = true
			if len(name) <= 2 && !strings.EqualFold(name, candidate) {
				continue // too short to guess from
			}
			d := distance(name, candidate)
			if d <= limit && (!found || d < bestDistance) {
				best, bestKind, bestDistance, found = candidate, c.what(c.scopes[s].names[candidate]), d, true
			}
		}
	}
	return best, bestKind, found
}

// closest returns the candidate closest to a misspelled name, if one is close enough.
func closest(name string, candidates []string) (string, bool) {
	best, bestDistance, found := "", 0, false
	limit := min(len(name)/3+1, 3)
	for _, candidate := range candidates {
		if len(name) <= 2 && !strings.EqualFold(name, candidate) {
			continue // too short to guess from
		}
		d := distance(name, candidate)
		if d <= limit && (!found || d < bestDistance) {
			best, bestDistance, found = candidate, d, true
		}
	}
	return best, found
}

func sortedNames(names map[string]int32) []string {
	list := []string{}
	for name := range names {
		list = append(list, name)
	}
	sort.Strings(list)
	return list
}

// distance returns the number of single character edits (insert, delete, replace, or
// swap of two neighbours) that turn a into b.
func distance(a string, b string) int {
	x, y := []rune(a), []rune(b)
	before := make([]int, len(y)+1)
	previous := make([]int, len(y)+1)
	current := make([]int, len(y)+1)
	for j := 0; j <= len(y); j++ {
		previous[j] = j
	}
	for i := 1; i <= len(x); i++ {
		current[0] = i
		for j := 1; j <= len(y); j++ {
			cost := 1
			if x[i-1] == y[j-1] {
				cost = 0
			}
			best := previous[j-1] + cost
			if previous[j]+1 < best {
				best = previous[j] + 1
			}
			if current[j-1]+1 < best {
				best = current[j-1] + 1
			}
			if i > 1 && j > 1 && x[i-1] == y[j-2] && x[i-2] == y[j-1] && before[j-2]+1 < best {
				best = before[j-2] + 1
			}
			current[j] = best
		}
		for j := 0; j <= len(y); j++ {
			before[j] = previous[j]
			previous[j] = current[j]
		}
	}
	return previous[len(y)]
}

// use records that the declaration being checked refers to a package level variable or
// function, for the order of initialization.
func (c *checker) use(obj int32) {
	if c.depends == 0 {
		return
	}
	for _, have := range c.uses[c.depends] {
		if have == obj {
			return
		}
	}
	list := c.uses[c.depends]
	list = append(list, obj)
	c.uses[c.depends] = list
}

// notYet reports something that is comeback but that this version does not compile.
func (c *checker) notYet(span source.Span, what string, help []string) {
	c.report(diag.Diagnostic{
		Code:    diag.NotImplemented,
		Message: what + " are not supported yet",
		Primary: diag.Label{Span: span, Text: "not supported by this version of cb"},
		Notes:   []string{"this is part of the comeback language, but this version of cb does not compile it yet"},
		Help:    help,
	})
}
