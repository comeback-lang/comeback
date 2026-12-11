// Package codegen turns a checked syntax tree into LLVM IR.
//
// This generator walks the syntax tree directly, which is enough for functions without
// parameters and the builtin println. It is replaced when the compiler gets its
// intermediate representation, and is kept small for that reason.
package codegen

import (
	"path"
	"strconv"
	"strings"

	"github.com/comeback-lang/comeback/internal/check"
	"github.com/comeback-lang/comeback/internal/llvmir"
	"github.com/comeback-lang/comeback/internal/syntax"
)

// The C function println and print write with: ssize_t write(int, const void *, size_t).
// Every tier 1 target is 64 bit, so both ssize_t and size_t are i64.
const writeDeclaration = "i64 @write(i32, ptr, i64)"

// Emit returns the LLVM IR of a program. The tree must have passed the checker without
// a diagnostic.
func Emit(tree syntax.Tree, info check.Info) string {
	m := llvmir.New(path.Base(strings.ReplaceAll(tree.File.Path, "\\", "/")))
	pkg := tree.Name(tree.Package)
	entry := []string{}
	for i, decl := range info.Inits {
		// The init functions share one name in the source, so each gets a number, in
		// the order they run. No other function can have such a name.
		name := symbol(pkg, "init."+strconv.Itoa(i))
		function(&m, tree, info, pkg, name, decl)
		entry = append(entry, "call void "+name+"()")
	}
	for _, decl := range info.Funcs {
		function(&m, tree, info, pkg, symbol(pkg, tree.Name(tree.Node(decl).A)), decl)
	}
	// The entry point the C runtime calls. It runs the init functions and then the
	// program's main, and reports success.
	entry = append(entry, "call void "+symbol(pkg, "main")+"()")
	entry = append(entry, "ret i32 0")
	m.Function("i32 @main()", entry)
	return m.Text()
}

// symbol returns the IR name of a function: its package and its name.
func symbol(pkg string, name string) string {
	return llvmir.Global(pkg + "." + name)
}

func function(m *llvmir.Module, tree syntax.Tree, info check.Info, pkg string, name string, decl int32) {
	body := block(m, tree, info, pkg, tree.Node(decl).B, []string{})
	body = append(body, "ret void")
	m.Function("internal void "+name+"()", body)
}

func block(m *llvmir.Module, tree syntax.Tree, info check.Info, pkg string, index int32, lines []string) []string {
	node := tree.Node(index)
	for i := 0; i < tree.ListLen(node.A); i++ {
		stmt := tree.Node(tree.ListAt(node.A, i))
		switch stmt.Kind {
		case syntax.NodeBlock:
			lines = block(m, tree, info, pkg, tree.ListAt(node.A, i), lines)
		case syntax.NodeExprStmt:
			lines = call(m, tree, info, pkg, stmt.A, lines)
		default:
			panic("internal compiler error: codegen met a statement the checker should have rejected")
		}
	}
	return lines
}

// call adds the instructions of one call statement.
func call(m *llvmir.Module, tree syntax.Tree, info check.Info, pkg string, index int32, lines []string) []string {
	node := tree.Node(index)
	target := info.Calls[index]
	switch target.Kind {
	case check.TargetFunction:
		lines = append(lines, "call void "+symbol(pkg, tree.Name(tree.Node(target.Decl).A))+"()")
		return lines
	case check.TargetPrintln, check.TargetPrint:
		// println writes its arguments separated by spaces and ends the line; print
		// writes them as they are, with nothing between or after them. All the
		// arguments are literals, so the whole text is known here and is one write.
		text := ""
		for i := 0; i < tree.ListLen(node.B); i++ {
			if i > 0 && target.Kind == check.TargetPrintln {
				text += " "
			}
			text += stringValue(tree, tree.ListAt(node.B, i))
		}
		if target.Kind == check.TargetPrintln {
			text += "\n"
		}
		if text == "" {
			return lines // print with nothing to write
		}
		m.Declare(writeDeclaration)
		lines = append(lines, "call i64 @write(i32 1, ptr "+m.Constant(text)+", i64 "+strconv.Itoa(len(text))+")")
		return lines
	}
	panic("internal compiler error: codegen met a call the checker did not resolve")
}

// stringValue returns the bytes a string literal stands for.
func stringValue(tree syntax.Tree, index int32) string {
	if tree.Node(index).Kind != syntax.NodeString {
		panic("internal compiler error: codegen met an argument that is not a string literal")
	}
	value, err := strconv.Unquote(tree.Text(index))
	if err != nil {
		panic("internal compiler error: the lexer accepted the string literal " + tree.Text(index) + " but it cannot be decoded")
	}
	return value
}
