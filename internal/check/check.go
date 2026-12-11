// Package check verifies the meaning of a parsed file: that names are declared, that
// calls fit what they call, and that the file is a program cb can build.
//
// This is the checker of the first compiler version. It knows functions without
// parameters or results and the builtin println. It reports every mistake it finds in
// one run, and it expects a tree the parser built without reporting anything.
package check

import (
	"strconv"

	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/syntax"
)

// TargetKind says what a call calls.
type TargetKind uint8

// The kinds of call target.
const (
	TargetNone     TargetKind = iota // the call did not check
	TargetPrintln                    // the builtin println
	TargetPrint                      // the builtin print
	TargetFunction                   // a function declared in the file
)

// Target is the function a call refers to.
type Target struct {
	Kind TargetKind
	Decl int32 // the NodeFuncDecl, for TargetFunction
}

// Info is what the checker learned about a file, for the passes that follow.
type Info struct {
	Calls []Target // indexed by node: the target of every NodeCall
	Funcs []int32  // the function declarations, in source order, one for each name; no init
	Inits []int32  // the init functions, in the order they run
	Main  int32    // the declaration of main, or 0
}

type checker struct {
	tree  syntax.Tree
	info  Info
	diags []diag.Diagnostic
	decls map[int32]int32 // identifier id to the first NodeFuncDecl with that name
}

// Check checks a file.
func Check(tree syntax.Tree) (Info, []diag.Diagnostic) {
	c := checker{tree: tree, decls: map[int32]int32{}}
	c.info.Calls = make([]Target, len(tree.Nodes))
	c.declarations()
	c.program()
	root := tree.Node(tree.Root)
	for i := 0; i < tree.ListLen(root.A); i++ {
		decl := tree.Node(tree.ListAt(root.A, i))
		if decl.Kind == syntax.NodeFuncDecl {
			c.block(decl.B)
		}
	}
	diag.Sort(c.diags)
	return c.info, c.diags
}

func (c *checker) report(d diag.Diagnostic) {
	c.diags = append(c.diags, d)
}

// declarations records the functions of the file and reports names declared twice.
func (c *checker) declarations() {
	root := c.tree.Node(c.tree.Root)
	for i := 0; i < c.tree.ListLen(root.A); i++ {
		index := c.tree.ListAt(root.A, i)
		decl := c.tree.Node(index)
		if decl.Kind != syntax.NodeFuncDecl {
			continue
		}
		name := c.tree.Node(decl.A)
		text := c.tree.Name(decl.A)
		if text == "init" {
			// A package may have any number of init functions. They are not names: they
			// run by themselves before main, in the order they are written.
			c.info.Inits = append(c.info.Inits, index)
			continue
		}
		if first, declared := c.decls[name.Name]; declared {
			c.report(diag.Diagnostic{
				Code:    diag.Redeclared,
				Message: "`" + text + "` is declared twice",
				Primary: diag.Label{Span: name.Span, Text: "declared again here"},
				Related: []diag.Label{{Span: c.tree.Node(c.tree.Node(first).A).Span, Text: "first declared here"}},
				Notes:   []string{"a name can be declared only once in a package"},
				Help:    []string{"remove one of the two declarations, or give one a different name"},
			})
			continue
		}
		c.decls[name.Name] = index
		c.info.Funcs = append(c.info.Funcs, index)
		if text == "main" {
			c.info.Main = index
		}
	}
}

// program checks that the file is a program: package main with a function main.
func (c *checker) program() {
	if c.tree.Package == 0 {
		return
	}
	pkg := c.tree.Node(c.tree.Package)
	name := c.tree.Name(c.tree.Package)
	if name != "main" {
		c.report(diag.Diagnostic{
			Code:    diag.NotMainPackage,
			Message: "package `" + name + "` is not a program",
			Primary: diag.Label{Span: pkg.Span, Text: "a program is `package main`"},
			Notes:   []string{"cb builds and runs programs; a program is a package named `main` with a function `main`, where execution starts"},
			Fixes:   []diag.Fix{{Span: pkg.Span, Replacement: "main", Text: "name the package"}},
		})
		return
	}
	if c.info.Main == 0 {
		c.report(diag.Diagnostic{
			Code:    diag.MissingMain,
			Message: "the program has no function `main`",
			Primary: diag.Label{Span: pkg.Span, Text: "`package main` is a program, and a program starts in `main`"},
			Help:    []string{"declare it: `func main() {}`"},
		})
	}
}

func (c *checker) block(index int32) {
	block := c.tree.Node(index)
	for i := 0; i < c.tree.ListLen(block.A); i++ {
		c.statement(c.tree.ListAt(block.A, i))
	}
}

func (c *checker) statement(index int32) {
	stmt := c.tree.Node(index)
	switch stmt.Kind {
	case syntax.NodeBlock:
		c.block(index)
	case syntax.NodeExprStmt:
		expr := c.tree.Node(stmt.A)
		switch expr.Kind {
		case syntax.NodeCall:
			c.call(stmt.A)
		case syntax.NodeString:
			c.report(diag.Diagnostic{
				Code:    diag.UnusedValue,
				Message: "this string is not used",
				Primary: diag.Label{Span: expr.Span, Text: "a value by itself does nothing"},
				Fixes:   []diag.Fix{{Span: expr.Span, Replacement: "println(" + c.tree.Text(stmt.A) + ")", Text: "to print it, pass it to `println`"}},
			})
		case syntax.NodeIdent:
			name := c.tree.Name(stmt.A)
			target, ok := c.resolve(stmt.A)
			if !ok {
				return
			}
			what := "function"
			if target.Kind != TargetFunction {
				what = "builtin"
			}
			c.report(diag.Diagnostic{
				Code:    diag.UnusedValue,
				Message: "the " + what + " `" + name + "` is named but not called",
				Primary: diag.Label{Span: expr.Span, Text: "a name by itself does nothing"},
				Fixes:   []diag.Fix{{Span: expr.Span, Replacement: name + "()", Text: "to call it, add parentheses"}},
			})
		}
	}
}

// resolve finds what an identifier names. It reports the identifier when nothing
// declares it.
func (c *checker) resolve(index int32) (Target, bool) {
	ident := c.tree.Node(index)
	if decl, ok := c.decls[ident.Name]; ok {
		return Target{Kind: TargetFunction, Decl: decl}, true
	}
	name := c.tree.Name(index)
	switch name {
	case "println":
		return Target{Kind: TargetPrintln}, true
	case "print":
		return Target{Kind: TargetPrint}, true
	case "init":
		c.report(diag.Diagnostic{
			Code:    diag.Undefined,
			Message: "`init` cannot be called or named",
			Primary: diag.Label{Span: ident.Span, Text: "`init` is not a name a program can use"},
			Notes:   []string{"the functions named `init` run by themselves, in the order they are written, before `main` starts"},
			Help:    []string{"put the code in a function with another name, and call that from `init` and from here"},
		})
		return Target{}, false
	}
	if kind, known := predeclared(name); known {
		d := diag.Diagnostic{
			Code:    diag.NotImplemented,
			Message: "the " + kind + " `" + name + "` is not supported yet",
			Primary: diag.Label{Span: ident.Span, Text: "not supported by this version of cb"},
			Notes:   []string{"this is part of the comeback language, but this version of cb does not compile it yet"},
		}
		c.report(d)
		return Target{}, false
	}
	d := diag.Diagnostic{
		Code:    diag.Undefined,
		Message: "undefined name `" + name + "`",
		Primary: diag.Label{Span: ident.Span, Text: "nothing with this name is declared"},
	}
	if name == "nil" {
		d.Primary.Text = "comeback has no `nil`"
		d.Notes = []string{"in comeback a value that may be absent has an optional type, written `T?`, and the compiler checks every use of it"}
		c.report(d)
		return Target{}, false
	}
	if similar, kind, found := c.similar(name); found {
		d.Fixes = []diag.Fix{{Span: ident.Span, Replacement: similar, Text: "a " + kind + " with a similar name exists"}}
	} else {
		d.Help = []string{"check the spelling, or declare a function with this name"}
	}
	c.report(d)
	return Target{}, false
}

// predeclared recognizes the names the language declares by itself, other than println
// and print.
// This version of the compiler implements none of them, and says so: a program that
// uses one is not misspelling anything.
func predeclared(name string) (string, bool) {
	switch name {
	case "append", "cap", "clear", "clone", "close", "complex", "copy", "delete", "imag", "len",
		"make", "max", "min", "new", "panic", "real", "recover", "replace", "swap", "take":
		return "builtin function", true
	case "any", "bool", "byte", "comparable", "complex64", "complex128", "error", "float32", "float64",
		"int", "int8", "int16", "int32", "int64", "rune", "string",
		"uint", "uint8", "uint16", "uint32", "uint64", "uintptr":
		return "predeclared type", true
	case "true", "false", "iota":
		return "predeclared constant", true
	}
	return "", false
}

// similar returns the declared name closest to a misspelled one, if one is close enough
// to be what the programmer most likely meant.
func (c *checker) similar(name string) (string, string, bool) {
	limit := min(len(name)/3+1, 3)
	best, bestKind, bestDistance, found := "", "", 0, false
	consider := func(candidate string, kind string) {
		d := distance(name, candidate)
		if d <= limit && (!found || d < bestDistance) {
			best, bestKind, bestDistance, found = candidate, kind, d, true
		}
	}
	for _, decl := range c.info.Funcs {
		consider(c.tree.Name(c.tree.Node(decl).A), "function")
	}
	for _, builtin := range []string{"println", "print"} {
		if _, shadowed := c.declared(builtin); !shadowed {
			consider(builtin, "builtin")
		}
	}
	return best, bestKind, found
}

// declared returns the declaration of a function by its name.
func (c *checker) declared(name string) (int32, bool) {
	id, ok := c.tree.Names.Lookup(name)
	if !ok {
		return 0, false
	}
	decl, declared := c.decls[id]
	return decl, declared
}

// distance returns the number of single character edits (insert, delete, replace, or
// swap of two neighbors) that turn a into b.
func distance(a string, b string) int {
	x, y := []rune(a), []rune(b)
	before := make([]int, len(y)+1) // the row two above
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

// call checks a call and returns whether its target is known.
func (c *checker) call(index int32) bool {
	call := c.tree.Node(index)
	callee := c.tree.Node(call.A)
	count := c.tree.ListLen(call.B)
	target := Target{}
	switch callee.Kind {
	case syntax.NodeIdent:
		resolved, ok := c.resolve(call.A)
		if !ok {
			c.arguments(call.B)
			return false
		}
		target = resolved
	case syntax.NodeString:
		d := diag.Diagnostic{
			Code:    diag.NotCallable,
			Message: "a string cannot be called",
			Primary: diag.Label{Span: callee.Span, Text: "this is a string, not a function"},
			Notes:   []string{"only functions can be called"},
		}
		if count == 0 {
			d.Fixes = []diag.Fix{{Span: call.Span, Replacement: "println(" + c.tree.Text(call.A) + ")", Text: "to print the string, pass it to `println`"}}
		}
		c.report(d)
		c.arguments(call.B)
		return false
	case syntax.NodeCall:
		if c.call(call.A) {
			c.noValue(call.A, "so there is nothing here to call")
		}
		c.arguments(call.B)
		return false
	default:
		return false
	}

	c.info.Calls[index] = target
	if target.Kind == TargetFunction && count > 0 {
		name := c.tree.Name(call.A)
		first := c.tree.Node(c.tree.ListAt(call.B, 0))
		last := c.tree.Node(c.tree.ListAt(call.B, count-1))
		given, label := "1 was given", "unexpected argument"
		if count > 1 {
			given, label = strconv.Itoa(count)+" were given", "unexpected arguments"
		}
		c.report(diag.Diagnostic{
			Code:    diag.WrongArgumentCount,
			Message: "`" + name + "` takes no arguments, but " + given,
			Primary: diag.Label{Span: source.Span{Start: first.Span.Start, End: last.Span.End}, Text: label},
			Related: []diag.Label{{Span: c.tree.Node(c.tree.Node(target.Decl).A).Span, Text: "`" + name + "` is declared here without parameters"}},
			Fixes:   []diag.Fix{{Span: call.Span, Replacement: name + "()", Text: "call it without arguments"}},
		})
	}
	c.arguments(call.B)
	return true
}

// arguments checks the arguments of a call. In this version of the compiler the only
// values are string literals, so anything else among the arguments is reported.
func (c *checker) arguments(list int32) {
	for i := 0; i < c.tree.ListLen(list); i++ {
		index := c.tree.ListAt(list, i)
		arg := c.tree.Node(index)
		switch arg.Kind {
		case syntax.NodeCall:
			if c.call(index) {
				c.noValue(index, "so it cannot be an argument")
			}
		case syntax.NodeIdent:
			if _, ok := c.resolve(index); ok {
				c.report(diag.Diagnostic{
					Code:    diag.NotImplemented,
					Message: "functions used as values are not supported yet",
					Primary: diag.Label{Span: arg.Span, Text: "`" + c.tree.Name(index) + "` is a function, and it is not called here"},
					Notes:   []string{"this is part of the comeback language, but this version of cb does not compile it yet"},
				})
			}
		}
	}
}

// noValue reports a call that stands where a value is needed.
func (c *checker) noValue(index int32, consequence string) {
	call := c.tree.Node(index)
	target := c.info.Calls[index]
	name := c.tree.Name(call.A)
	d := diag.Diagnostic{
		Code:    diag.NoValue,
		Message: "`" + name + "` does not return a value",
		Primary: diag.Label{Span: call.Span, Text: "this call produces no value, " + consequence},
		Help:    []string{"call `" + name + "` in a statement of its own"},
	}
	if target.Kind == TargetFunction {
		d.Related = []diag.Label{{Span: c.tree.Node(c.tree.Node(target.Decl).A).Span, Text: "`" + name + "` is declared here without a result"}}
	} else {
		d.Notes = []string{"the builtin `" + name + "` writes its arguments to standard output and returns nothing"}
	}
	c.report(d)
}
