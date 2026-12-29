package main

import "fmt"

type Node struct {
	left  *Node
	right *Node
}

func create(d int) *Node {
	if d == 0 {
		return &Node{}
	}
	return &Node{left: create(d - 1), right: create(d - 1)}
}

func (n *Node) check() int {
	if n.left == nil {
		return 1
	}
	return 1 + n.left.check() + n.right.check()
}

func main() {
	maxDepth := 18
	stretch := create(maxDepth + 1)
	fmt.Println("stretch", stretch.check())
	long := create(maxDepth)
	for d := 4; d <= maxDepth; d += 2 {
		iters := 1 << (maxDepth - d + 4)
		sum := 0
		for i := 0; i < iters; i++ {
			t := create(d)
			sum += t.check()
		}
		fmt.Println(iters, d, sum)
	}
	fmt.Println("long", long.check())
}
