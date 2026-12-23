// Package cuts serves the tests that cut a program at every byte and hand what is left
// to the front end. There are more than a million cuts of the test programs, and most
// of them say nothing that another does not say: the package tells which are worth the
// whole way.
package cuts

import (
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/syntax"
)

// Closed is what [Open] says of a cut that leaves no bracket open.
const Closed = -1

// Open says of every cut of a text, from none of it to all of it, whether a bracket is
// left open. Such a cut is no program. For one that leaves a bracket open it holds
// where the declaration around the bracket starts, and [Closed] for the others.
func Open(text string) []int {
	toks, _ := syntax.Lex(source.New("cut.cb", text))
	open := make([]int, 0, len(text)+1)
	depth, declaration, at := 0, 0, 0
	for cut := 0; cut <= len(text); cut++ {
		for at < len(toks) && toks[at].Span.End <= cut {
			span := toks[at].Span
			switch text[span.Start:span.End] {
			case "{", "(", "[":
				depth++
			case "}", ")", "]":
				depth--
			default:
				// A declaration starts at the left edge, outside every bracket.
				if depth == 0 && span.End > span.Start && (span.Start == 0 || text[span.Start-1] == '\n') {
					declaration = span.Start
				}
			}
			at++
		}
		if depth > 0 {
			open = append(open, declaration)
		} else {
			open = append(open, Closed)
		}
	}
	return open
}

// A Program tells one cut from the next: a cut inside a comment or a space has the
// tokens of the cut before it, and so is the same program.
type Program struct {
	from   int
	tokens int
	end    int
}

// ProgramOf returns the program that the tokens of a cut make. The text they are of
// starts at the declaration `from`, or is the whole of the cut when it is [Closed].
func ProgramOf(from int, toks []syntax.Token) Program {
	p := Program{from: from, tokens: len(toks)}
	for _, tok := range toks {
		if tok.Kind != syntax.EOF && tok.Span.End > tok.Span.Start && tok.Span.End > p.end {
			p.end = tok.Span.End
		}
	}
	return p
}
