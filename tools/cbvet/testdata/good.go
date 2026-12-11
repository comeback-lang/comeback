// Clean Convertible Go that uses the allowed form of every construct the rules restrict.
package fixture

import (
	"errors"
	"fmt"
	"sort"
	"strings"
)

type node struct {
	kind  int
	left  int32
	right int32
	name  string
}

type tree struct {
	nodes []node
	names map[string]int
}

var keywords = []string{"func", "package"}

var errEmpty = errors.New("empty input")

func (t *tree) add(n node) int {
	t.nodes = append(t.nodes, n)
	return len(t.nodes) - 1
}

func parse(src string) (tree, error) {
	if src == "" {
		return tree{}, errEmpty
	}
	var t tree
	t.add(node{kind: 1, name: src[0:1]})
	return t, nil
}

func count(src string) (int, error) {
	t, err := parse(src)
	if err != nil {
		return 0, err
	}
	return len(t.nodes), nil
}

func sortedNames(t tree) []string {
	var keys []string
	for k := range t.names {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func describe(t tree, src string) string {
	n, err := count(src)
	if err != nil {
		return fmt.Sprintf("error: %s", err.Error())
	}
	window := t.nodes[0:n]
	total := 0
	for _, nd := range window {
		total += nd.kind
	}
	sort.Slice(t.nodes, func(i, j int) bool { return t.nodes[i].kind < t.nodes[j].kind })
	defer func() { total = 0 }()
	return fmt.Sprintf("%d nodes, %q, %x, 100%%", total, strings.Join(keywords, " "), n)
}

func update(n *node, kind int) {
	n.kind = kind
	p := &n.left
	*p = 0
}
