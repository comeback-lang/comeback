// Package words says where a program gives values away and where it frees them: `moved` behind what is given away, and
// `frees pages` where a block is left, behind its brace or behind the `return`, `break` or `continue` that leaves it. It
// reads the MIR behind the checks, so the words are what the program does. An editor shows them between the code, and so
// can any page that shows a program.
//
// Both words speak of values that have one owner. A string, a channel or a `shared` value may be held in several places:
// where one of them ends, a count is given back, and the memory is freed only when nothing else holds it. Nothing is
// said of these.
package words

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/types"
)

// Kind says what a word is about.
type Kind uint8

// The kinds of word.
const (
	Moved Kind = iota // a value has another owner from here on
	Freed             // values are freed here
)

// Tip says in a sentence what a word of this kind means.
func (k Kind) Tip() string {
	if k == Moved {
		return "The value has another owner from here on."
	}
	return "What these variables own is freed here, unless it was given away on the way."
}

// Word is one word, and the offset in the text of its file that it stands behind.
type Word struct {
	At   int
	Kind Kind
	Text string
}

// leaves are the words with which the source says that a block is left.
var leaves = []string{"}", "return", "break", "continue", "goto"}

// Of returns the words of one file, in the order of their places. text is what the file says, and start is where it
// begins among the files of the program. A program that is not right has no MIR, and so it has no words.
func Of(p mir.Program, text string, start int) []Word {
	moved, freed, places := map[int]bool{}, map[int][]string{}, []int{}
	for _, f := range p.Funcs {
		if f.Made || f.Span.Start < start || f.Span.Start >= start+len(text) {
			continue
		}
		for _, m := range Moves(p.Types, f) {
			if at := m.Span.Start - start; at >= 0 && m.Span.End <= start+len(text) && !returned(text, at) {
				moved[m.Span.End-start] = true
				places = append(places, m.Span.End-start)
			}
		}
		// A value that is freed only if it is still there has a block of its own, and a function with type parameters is
		// here once for each list of types that it is used with.
		for _, block := range f.Blocks {
			for _, s := range block.Stmts {
				if s.Kind != mir.StmtDrop || s.Base.Global || len(s.Base.Proj) > 0 || !left(text, s.Span.Start-start) {
					continue // a value that is replaced, or what a panic frees on its way
				}
				local := f.Locals[s.Base.Root]
				if local.Name == "" || p.Types.IsCopy(local.Type) {
					continue
				}
				at := s.Span.End - start
				if !slices.Contains(freed[at], local.Name) {
					freed[at] = append(freed[at], local.Name)
					places = append(places, at)
				}
			}
		}
	}
	slices.Sort(places)
	found := []Word{}
	for _, at := range slices.Compact(places) {
		if moved[at] {
			found = append(found, Word{At: at, Kind: Moved, Text: "moved"})
		}
		if len(freed[at]) > 0 {
			found = append(found, Word{At: at, Kind: Freed, Text: "frees " + strings.Join(freed[at], ", ")})
		}
	}
	return found
}

// left reports whether a block is left at a place. A name that begins as one of the words does is no such place.
func left(text string, at int) bool {
	if at < 0 || at > len(text) {
		return false
	}
	for _, word := range leaves {
		if rest, is := strings.CutPrefix(text[at:], word); is {
			next, _ := utf8.DecodeRuneInString(rest)
			return word == "}" || next != '_' && !unicode.IsLetter(next) && !unicode.IsDigit(next)
		}
	}
	return false
}

// Move is a value that is given away: the place that names it, and where its variable is declared. Part is set where
// only a part of what the variable holds is given away.
type Move struct {
	Span source.Span
	Of   source.Span
	Part bool
}

// Moves returns the places where a function gives away what a variable of its own holds, or a part of it.
func Moves(T types.Table, f mir.Func) []Move {
	out, list := []Move{}, []mir.Operand{}
	for _, block := range f.Blocks {
		for _, s := range block.Stmts {
			if s.Kind == mir.StmtAssign {
				list = append(list, s.A, s.B)
				list = append(list, s.Args...)
			}
		}
		list = append(list, block.Term.A)
		for _, a := range block.Term.Args {
			list = append(list, a.Value)
		}
	}
	for _, o := range list {
		if o.Kind != mir.OperandMove || o.Place.Global || o.Span.End == 0 {
			continue
		}
		if local := f.Locals[o.Place.Root]; local.Name != "" && !local.Ref && !T.IsCopy(o.Type) {
			out = append(out, Move{Span: o.Span, Of: local.Span, Part: len(o.Place.Proj) > 0})
		}
	}
	return out
}

// returned reports whether the statement that a place is in begins with `return`: what is returned is given away as
// the word says.
func returned(text string, at int) bool {
	line := strings.LastIndexAny(text[:at], "\n;{") + 1
	return strings.HasPrefix(strings.TrimLeft(text[line:at], " \t"), "return")
}
