package own

import (
	"github.com/comeback-lang/comeback/internal/mir"
)

// The body of a loop over a function takes a variable that it gives away out of a slot of the
// function around the loop when a turn begins, and puts back what is there where the turn ends. That
// function has to know what it finds in the slot afterwards, and the body says it: this file answers
// it from the values that the body holds.

// A Rest is what is left of a place at a point of a function.
type Rest uint8

const (
	// Nowhere says that control never comes to the point.
	Nowhere Rest = iota
	// Whole says that the place holds its value, with every part of it.
	Whole
	// Gone says that the value, or a part of it, was moved away on every way.
	Gone
	// Unsure says that it is one or the other.
	Unsure
)

// Join returns what is known of a place where it is one or the other of two.
func (a Rest) Join(b Rest) Rest {
	switch {
	case a == Nowhere || a == b:
		return b
	case b == Nowhere:
		return a
	}
	return Unsure
}

// Left says for each point of a function, which is before a statement that puts something back,
// what is left there of the place that the statement takes it from.
func Left(p mir.Program, f mir.Func, points []Point) []Rest {
	facts := analyze(p, f)
	out := []Rest{}
	for _, at := range points {
		if !facts.reached[at.Block] {
			out = append(out, Nowhere)
			continue
		}
		s := f.Blocks[at.Block].Stmts[at.Stmt]
		k, _ := facts.paths.find(s.Args[0].Place)
		bits := facts.Trace(at.Block).Before[at.Stmt]
		rest := Whole
		facts.each(k, func(part int32) {
			switch {
			case bits[part]&holds == 0:
				rest = Gone
			case bits[part] != holds && rest != Gone:
				rest = Unsure
			}
		})
		out = append(out, rest)
	}
	return out
}
