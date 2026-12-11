package syntax

import (
	"strings"

	"github.com/comeback-lang/comeback/internal/intern"
	"github.com/comeback-lang/comeback/internal/source"
)

// NodeKind identifies a node of the syntax tree.
type NodeKind uint8

// The node kinds, with what the fields A and B of each hold.
const (
	NodeNone     NodeKind = iota // index 0 of every tree: stands for "no node"
	NodeBad                      // a construct that could not be parsed and was reported
	NodeFile                     // A: list of declarations
	NodeFuncDecl                 // A: name (NodeIdent), B: body (NodeBlock)
	NodeBlock                    // A: list of statements
	NodeExprStmt                 // A: expression
	NodeCall                     // A: the function called, B: list of arguments
	NodeIdent                    // Name: the identifier
	NodeString                   // a string literal; its text is the node's span
)

// Node is one node of the syntax tree. Nodes refer to each other by index, never by
// pointer, and every node keeps the exact span of the source it was parsed from.
type Node struct {
	Kind NodeKind
	Span source.Span
	Name int32 // id of an identifier in Tree.Names
	A    int32
	B    int32
}

// Tree is the syntax tree of one file. All its nodes live in one slice.
type Tree struct {
	File    source.File
	Nodes   []Node
	Lists   []int32 // child lists: a length followed by that many node indices
	Names   intern.Table
	Root    int32 // the NodeFile
	Package int32 // the NodeIdent of the package clause, or 0 if the file has none
	// Broken is set when some part of the file was not parsed. Checks that reason about
	// the whole file, such as whether a name is declared, must then stay silent: the
	// declaration they miss may be in the part that was lost.
	Broken bool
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

// Dump returns the tree as indented text, one node a line, for tests and debugging.
func Dump(t Tree) string {
	var b strings.Builder
	dumpNode(&b, t, t.Root, 0)
	return b.String()
}

func dumpNode(b *strings.Builder, t Tree, index int32, depth int) {
	n := t.Nodes[index]
	b.WriteString(strings.Repeat("  ", depth))
	switch n.Kind {
	case NodeFile:
		b.WriteString("File")
		if t.Package != 0 {
			b.WriteString(" package=" + t.Name(t.Package))
		}
		b.WriteString("\n")
		dumpList(b, t, n.A, depth+1)
	case NodeFuncDecl:
		b.WriteString("FuncDecl " + t.Name(n.A) + "\n")
		dumpNode(b, t, n.B, depth+1)
	case NodeBlock:
		b.WriteString("Block\n")
		dumpList(b, t, n.A, depth+1)
	case NodeExprStmt:
		b.WriteString("ExprStmt\n")
		dumpNode(b, t, n.A, depth+1)
	case NodeCall:
		b.WriteString("Call\n")
		dumpNode(b, t, n.A, depth+1)
		dumpList(b, t, n.B, depth+1)
	case NodeIdent:
		b.WriteString("Ident " + t.Name(index) + "\n")
	case NodeString:
		b.WriteString("String " + t.Text(index) + "\n")
	case NodeBad:
		b.WriteString("Bad\n")
	default:
		b.WriteString("None\n")
	}
}

func dumpList(b *strings.Builder, t Tree, list int32, depth int) {
	for i := 0; i < t.ListLen(list); i++ {
		dumpNode(b, t, t.ListAt(list, i), depth)
	}
}
