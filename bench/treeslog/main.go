package main

import "fmt"

// The trees of binarytrees, each in a slice of its own: a node is an element, a link is an index
// of 4 bytes, and a tree is freed as a whole. An index of -1 is no link.

type Ref int32

type Node struct {
	left  Ref
	right Ref
}

type Log []Node

func (l *Log) Push(n Node) Ref {
	*l = append(*l, n)
	return Ref(len(*l) - 1)
}

func create(t *Log, d int) Ref {
	if d == 0 {
		return t.Push(Node{left: -1, right: -1})
	}
	l := create(t, d-1)
	r := create(t, d-1)
	return t.Push(Node{left: l, right: r})
}

func check(t Log, at Ref) int {
	n := &t[at]
	if n.left < 0 || n.right < 0 {
		return 1
	}
	return 1 + check(t, n.left) + check(t, n.right)
}

func main() {
	maxDepth := 18
	var stretch Log
	top := create(&stretch, maxDepth+1)
	fmt.Println("stretch", check(stretch, top))
	var long Log
	root := create(&long, maxDepth)
	for d := 4; d <= maxDepth; d += 2 {
		iters := 1 << (maxDepth - d + 4)
		sum := 0
		for i := 0; i < iters; i++ {
			var t Log
			r := create(&t, d)
			sum += check(t, r)
		}
		fmt.Println(iters, d, sum)
	}
	fmt.Println("long", check(long, root))
}
