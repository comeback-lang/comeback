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
// freed in the room of one call. The one for a tree does the same along both of its
// fields, so a tree of any height is freed so as well.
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
		_, treeBetween := function("frees what a Tree owns between its fields left and right")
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
			{"nor the one for a node that may be absent", treeBody, "call void " + maybeTree + "(", 0},
			{"what lies between the fields of a tree frees no node", treeBetween, "call void " + tree + "(", 0},
			{"nor a node that may be absent", treeBetween, "call void " + maybeTree + "(", 0},
			{"the function for a tree walks down along the first field", treeBody, "\ndown0:\n", 1},
			{"and along the second", treeBody, "\ndown1:\n", 1},
			{"and gives up a node on the way back from each, and the first at the end", treeBody, "call void @free(ptr ", 3},
		} {
			if got := strings.Count(tc.in, tc.part); got != tc.want {
				t.Errorf("%s: %s: %q stands %d times, want %d, in:\n%s", name, tc.what, tc.part, got, tc.want, tc.in)
			}
		}
	}
}

// TestAWalkKeepsNoValueFromBlockToBlock reads the function that frees a node with several links, of both
// kinds. A build without -O gives each value that is used in another block than the one which
// makes it a place of its own in the frame, so with one such value for each link the frame grew with the links: a
// syntax tree, whose nodes are reached through slices too, then ran out of stack at a third of the height.
func TestAWalkKeepsNoValueFromBlockToBlock(t *testing.T) {
	ir := irFor(t, `package main

type Wide struct {
	a, b *Wide?
	name string
	c    shared Wide?
	d    *Wide?
	kids []*Wide
}

func main() {
	var w *Wide? = new(Wide{name: "a"})
	if x := &w { println(x.name) }
}
`, everyTarget()["linux amd64"])
	at := strings.Index(ir, "; frees what a *Wide owns\n")
	if at < 0 {
		t.Fatalf("the module has no function that frees a *Wide")
	}
	body := ir[at:]
	body = body[:strings.Index(body, "\n}\n")]
	block, made, slots, links := "", map[string]string{}, map[string]bool{}, 0
	for _, line := range strings.Split(body, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasSuffix(line, ":") {
			block = line
			if strings.HasPrefix(line, "link") {
				links++
			}
			continue
		}
		name, value, defines := strings.Cut(line, " = ")
		if !defines {
			name, value = "", line
		}
		for _, word := range strings.FieldsFunc(value, func(r rune) bool { return strings.ContainsRune(" ,()", r) }) {
			if from, known := made[word]; known && from != block && !slots[word] {
				t.Errorf("%s is made below %q and used below %q, in %q", word, from, block, line)
			}
		}
		if defines {
			made[name], slots[name] = block, strings.HasPrefix(value, "alloca ")
		}
	}
	if links != 4 || len(made) < 20 {
		t.Errorf("the walk goes down %d links and makes %d values, want 4 and more than 20:\n%s", links, len(made), body)
	}
}

// chainCloneProgram clones a list and a tree.
const chainCloneProgram = `package main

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
	other := clone(list)
	second := clone(tree)
	if _ := &other {
		println("a list")
	}
	if _ := &second {
		println("a tree")
	}
}
`

// TestAChainIsClonedInALoop reads the functions that make a pointer to the node of a
// list and of a tree a pointer of its own. Neither calls itself: each follows the last
// field that holds a node in a loop, so a list of any length is cloned in the room of
// one call. The other field of a tree is cloned by a call, as any field that may hold a
// node is.
func TestAChainIsClonedInALoop(t *testing.T) {
	for name, on := range everyTarget() {
		ir := irFor(t, chainCloneProgram, on)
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
		const copies = " a copy that owns what it holds"
		list, listBody := function("makes the bytes of a *Node" + copies)
		maybeList, _ := function("makes the bytes of a *Node?" + copies)
		tree, treeBody := function("makes the bytes of a *Tree" + copies)
		maybeTree, _ := function("makes the bytes of a *Tree?" + copies)
		for _, tc := range []struct {
			what string
			in   string
			part string
			want int
		}{
			{"the function for a list does not call itself", listBody, "@" + list[1:] + "(ptr", 1},
			{"nor the function for a node that may be absent", listBody, "call void " + maybeList + "(", 0},
			{"it goes down the chain in a loop", listBody, "\nstep:\n", 1},
			{"with one allocation at each step", listBody, "call ptr @cb.alloc(", 1},
			{"the function for a tree does not call itself", treeBody, "@" + tree[1:] + "(ptr", 1},
			{"the other field of a tree is cloned by a call", treeBody, "call void " + maybeTree + "(", 1},
		} {
			if got := strings.Count(tc.in, tc.part); got != tc.want {
				t.Errorf("%s: %s: %q stands %d times, want %d, in:\n%s", name, tc.what, tc.part, got, tc.want, tc.in)
			}
		}
	}
}
