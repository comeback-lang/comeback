package check

import (
	"github.com/comeback-lang/comeback/internal/syntax"
	"github.com/comeback-lang/comeback/internal/types"
)

// spelling says how the messages name the two types that have two names. `byte` is `uint8` and
// `rune` is `int32`, and a message writes the name that the program writes. A program that writes
// both `byte` and `uint8` holds bytes in its slices and its arrays, and counts with the other; one
// that writes neither has its bytes from a string.
func (c *checker) spelling() {
	names := []string{"byte", "uint8", "rune", "int32"}
	written := make([]bool, len(names))
	for i, n := range c.tree.Nodes {
		if n.Kind != syntax.NodeIdent {
			continue
		}
		name := c.tree.Name(int32(i))
		for k := range names {
			if name == names[k] && !written[k] && !c.tree.File.Part(n.Span.Start).Held {
				written[k] = true
			}
		}
	}
	c.info.Types.Spell(spelled(written[0], written[1]), spelled(written[2], written[3]))
}

// spelled returns the spelling for a program that writes the second name of a type, the first
// name, both, or neither.
func spelled(second bool, first bool) types.Spelling {
	switch {
	case second && first:
		return types.InLists
	case first:
		return types.FirstName
	}
	return types.SecondName
}
