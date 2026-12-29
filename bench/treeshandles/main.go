package main

import "fmt"

// The trees of binarytrees in one Arena: a node is a value in the Arena, a link is a Handle, and
// the nodes of a tree are taken out one by one, so that their room is used for the next tree.
// The Arena does what the one of comeback does: a generation in each slot, and a list of the
// slots that are free. A generation of 0 is no link.

type Handle struct {
	slot       uint32
	generation uint32
}

type slot[T any] struct {
	generation uint32
	used       bool
	value      T
}

type Arena[T any] struct {
	slots []slot[T]
	free  []uint32
	count int
}

func (a *Arena[T]) Insert(v T) Handle {
	if n := len(a.free); n > 0 {
		i := a.free[n-1]
		a.free = a.free[:n-1]
		a.count++
		s := &a.slots[i]
		s.value, s.used = v, true
		return Handle{slot: i, generation: s.generation}
	}
	i := len(a.slots)
	a.slots = append(a.slots, slot[T]{generation: 1, used: true, value: v})
	a.count++
	return Handle{slot: uint32(i), generation: 1}
}

func (a *Arena[T]) Get(h Handle) (*T, bool) {
	if int(h.slot) >= len(a.slots) {
		return nil, false
	}
	s := &a.slots[h.slot]
	if s.generation != h.generation || !s.used {
		return nil, false
	}
	return &s.value, true
}

func (a *Arena[T]) Remove(h Handle) (T, bool) {
	var zero T
	p, ok := a.Get(h)
	if !ok {
		return zero, false
	}
	v := *p
	s := &a.slots[h.slot]
	s.value, s.used = zero, false
	s.generation++
	if s.generation != 0 {
		a.free = append(a.free, h.slot)
	}
	a.count--
	return v, true
}

type Node struct {
	left  Handle
	right Handle
}

func create(t *Arena[Node], d int) Handle {
	if d == 0 {
		return t.Insert(Node{})
	}
	l := create(t, d-1)
	r := create(t, d-1)
	return t.Insert(Node{left: l, right: r})
}

func check(t *Arena[Node], at Handle) int {
	n, ok := t.Get(at)
	if !ok {
		return 0
	}
	if n.left.generation == 0 || n.right.generation == 0 {
		return 1
	}
	return 1 + check(t, n.left) + check(t, n.right)
}

func remove(t *Arena[Node], at Handle) {
	n, ok := t.Remove(at)
	if !ok || n.left.generation == 0 || n.right.generation == 0 {
		return
	}
	remove(t, n.left)
	remove(t, n.right)
}

func main() {
	maxDepth := 18
	var nodes Arena[Node]
	stretch := create(&nodes, maxDepth+1)
	fmt.Println("stretch", check(&nodes, stretch))
	remove(&nodes, stretch)
	long := create(&nodes, maxDepth)
	for d := 4; d <= maxDepth; d += 2 {
		iters := 1 << (maxDepth - d + 4)
		sum := 0
		for i := 0; i < iters; i++ {
			t := create(&nodes, d)
			sum += check(&nodes, t)
			remove(&nodes, t)
		}
		fmt.Println(iters, d, sum)
	}
	fmt.Println("long", check(&nodes, long))
}
