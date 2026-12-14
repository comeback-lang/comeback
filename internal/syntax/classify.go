package syntax

import (
	"strings"

	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/source"
)

// Class is what a token is to a reader of the program, as the lexer and the parser read
// it. The highlighters of the editors are tested against it: whatever they color a token
// as, the compiler is the one that says what the token is.
type Class uint8

// The classes of tokens. Two groups have classes of their own, since they are what
// comeback adds to Go and what its safety rests on: ownership, and absence and errors.
const (
	ClassNone        Class = iota
	ClassKeyword           // one of Go's 25 keywords
	ClassOwnership         // inout, sink, shared, view or from, read as a keyword
	ClassAbsence           // or, read as a keyword
	ClassContextual        // extern, blocking or unsafe, read as a keyword
	ClassName              // an identifier, a contextual word read as a name included
	ClassString            // an interpreted string literal
	ClassRawString         // a raw string literal
	ClassRune              // a character literal
	ClassInt               // an integer literal
	ClassFloat             // a floating point literal
	ClassImaginary         // an imaginary literal
	ClassComment           // a line comment or a general comment
	ClassOperator          // an operator not in the classes below
	ClassBorrow            // a `&` that borrows: a prefix, not the binary operator
	ClassOptional          // the `?` of an optional type
	ClassResult            // the `!` of a result type, not the logical not
	ClassPunctuation       // ( ) [ ] { } , ; . :
	classCount
)

var classNames = [classCount]string{
	ClassNone: "none", ClassKeyword: "keyword", ClassOwnership: "keyword.ownership",
	ClassAbsence: "keyword.absence", ClassContextual: "keyword.contextual", ClassName: "name",
	ClassString: "string", ClassRawString: "string.raw", ClassRune: "rune",
	ClassInt: "number.int", ClassFloat: "number.float", ClassImaginary: "number.imaginary",
	ClassComment: "comment", ClassOperator: "operator", ClassBorrow: "operator.borrow",
	ClassOptional: "operator.optional", ClassResult: "operator.result",
	ClassPunctuation: "punctuation",
}

// String returns the name of a class, as the tests of the highlighters spell it.
func (c Class) String() string {
	if c < classCount {
		return classNames[c]
	}
	return "none"
}

// Mark is what the parser read a token as where the kind of the token alone does not
// say: a contextual word read as a keyword, a `&` that borrows, the `?` of an optional
// type and the `!` of a result type. At is the offset at which the token starts.
type Mark struct {
	At    int
	Class Class
}

// Classified is one token of a file with its class. Comments are tokens here.
type Classified struct {
	Span  source.Span
	Class Class
}

// Classify returns every token of a file, comments included, in the order of the text,
// each with what the lexer and the parser read it as. The semicolons the lexer inserts at
// the ends of lines are not in the text and are left out. It also returns what the lexer
// and the parser reported: after a mistake, the parser may have read the tokens that
// follow it otherwise than it would in a correct program.
func Classify(file source.File) ([]Classified, []diag.Diagnostic) {
	toks, diags := Lex(file)
	tree, parseDiags := Parse(file, toks)
	diags = append(diags, parseDiags...)
	marks := map[int]Class{}
	for _, m := range tree.Marks {
		marks[m.At] = m.Class
	}
	out := []Classified{}
	from := 0
	for _, tok := range toks {
		if tok.Kind == EOF {
			break
		}
		if tok.Span.End == tok.Span.Start {
			continue
		}
		out = comments(file.Text, from, tok.Span.Start, out)
		out = append(out, Classified{Span: tok.Span, Class: classOf(file, tok, marks)})
		from = tok.Span.End
	}
	out = comments(file.Text, from, len(file.Text), out)
	return out, diags
}

// classOf returns the class of a token that stands in the text.
func classOf(file source.File, tok Token, marks map[int]Class) Class {
	if class, ok := marks[tok.Span.Start]; ok {
		return class
	}
	switch tok.Kind {
	case Ident:
		return ClassName
	case Int:
		return ClassInt
	case Float:
		return ClassFloat
	case Imaginary:
		return ClassImaginary
	case Rune:
		return ClassRune
	case String:
		if strings.HasPrefix(file.Slice(tok.Span), "`") {
			return ClassRawString
		}
		return ClassString
	case LeftParen, RightParen, LeftBracket, RightBracket, LeftBrace, RightBrace, Comma,
		Semicolon, Period, Colon:
		return ClassPunctuation
	}
	if tok.Kind.IsKeyword() {
		return ClassKeyword
	}
	return ClassOperator
}

// comments appends the comments that stand in text between two offsets, where the
// lexer found nothing but white space and comments.
func comments(text string, from int, to int, out []Classified) []Classified {
	i := from
	for i < to {
		rest := text[i:to]
		switch {
		case strings.HasPrefix(rest, "//"):
			end := strings.IndexByte(rest, '\n')
			if end < 0 {
				end = len(rest)
			}
			if end > 0 && rest[end-1] == '\r' {
				end--
			}
			out = append(out, Classified{Span: source.Span{Start: i, End: i + end}, Class: ClassComment})
			i += end
		case strings.HasPrefix(rest, "/*"):
			end := strings.Index(rest[2:], "*/")
			if end < 0 {
				end = len(rest)
			} else {
				end += 4
			}
			out = append(out, Classified{Span: source.Span{Start: i, End: i + end}, Class: ClassComment})
			i += end
		default:
			i++
		}
	}
	return out
}

// KeywordList returns Go's keywords as the lexer knows them, in alphabetical order.
func KeywordList() []string {
	words := []string{}
	for k := keywordFirst + 1; k < keywordLast; k++ {
		words = append(words, k.String())
	}
	return words
}

// ContextualList returns the words comeback adds to Go's keywords, which are keywords
// only where the grammar expects them.
func ContextualList() []string {
	words := []string{}
	words = append(words, contextual...)
	return words
}

// OperatorList returns every operator and delimiter the lexer knows, longest first.
func OperatorList() []string {
	texts := []string{}
	for _, op := range operators {
		texts = append(texts, op.text)
	}
	return texts
}
