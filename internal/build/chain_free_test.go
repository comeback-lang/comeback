package build

import (
	"strings"
	"testing"
)

// chainProgram frees a list and a tree: nodes that hold a pointer to a node of their
// own type, in one field and in two.
const chainProgram = `package main

type Node struct {
	name string
	next *Node?
	tail []int
}

type Tree struct {
	left  *Tree?
	name  string
	right *Tree?
}

func main() {
	var list *Node? = new(Node{name: "a", next: none, tail: []int{1}})
	var tree *Tree? = new(Tree{left: none, name: "t", right: none})
	if _ := &list {
		println("a list")
	}
	if _ := &tree {
		println("a tree")
	}
}
`

// TestAChainIsFreedInALoop reads the functions that free a pointer to the node of a
// list and of a tree. The one for a list calls itself nowhere, not by way of the
// functions for what lies around the field it follows either: a list of any length is
// freed in the room of one call. The one for a tree follows the last of its two
// fields in the same way, and the other field is freed by a call, as any field that
// may hold a node is, in the function for what lies before the field that is followed.
func TestAChainIsFreedInALoop(t *testing.T) {
	for name, on := range everyTarget() {
		ir := irFor(t, chainProgram, on)
		function := func(comment string) (string, string) {
			at := strings.Index(ir, "; "+comment+"\n")
			if at < 0 {
				t.Fatalf("%s: the module has no function below %q", name, comment)
			}
			rest := ir[at:]
			body := rest[:strings.Index(rest, "\n}\n")]
			define := body[strings.Index(body, "define internal void ")+len("define internal void "):]
			return define[:strings.Index(define, "(")], body
		}
		list, listBody := function("frees what a *Node owns")
		maybeList, _ := function("frees what a *Node? owns")
		_, listBefore := function("frees what a Node owns before its field next")
		_, listAfter := function("frees what a Node owns after its field next")
		tree, treeBody := function("frees what a *Tree owns")
		maybeTree, _ := function("frees what a *Tree? owns")
		_, treeBefore := function("frees what a Tree owns before its field right")
		for _, tc := range []struct {
			what string
			in   string
			part string
			want int
		}{
			{"the function for a list does not call itself", listBody, "@" + list[1:] + "(ptr", 1},
			{"what lies before the field of a list frees no node", listBefore, "call void " + list + "(", 0},
			{"nor a node that may be absent", listBefore, "call void " + maybeList + "(", 0},
			{"what lies after the field of a list frees no node", listAfter, "call void " + list + "(", 0},
			{"nor a node that may be absent", listAfter, "call void " + maybeList + "(", 0},
			{"the function for a list walks down and back", listBody, "\ndown:\n", 1},
			{"and gives up each node on the way back", listBody, "call void @free(ptr ", 1},
			{"the function for a tree does not call itself", treeBody, "@" + tree[1:] + "(ptr", 1},
			{"the other field of a tree is freed by a call", treeBefore, "call void " + maybeTree + "(", 1},
		} {
			if got := strings.Count(tc.in, tc.part); got != tc.want {
				t.Errorf("%s: %s: %q stands %d times, want %d, in:\n%s", name, tc.what, tc.part, got, tc.want, tc.in)
			}
		}
	}
}
