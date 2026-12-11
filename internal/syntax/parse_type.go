package syntax

import (
	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/source"
)

// startsType reports whether a token can begin a type.
func (p *parser) startsType(tok Token) bool {
	switch tok.Kind {
	case Ident, LeftBracket, Map, Struct, LeftParen, Mul, Func, Interface, Chan, Arrow:
		return true
	}
	return false
}

// Type      = TypeName | TypeLit | "(" Type ")" .
// TypeName  = identifier .
// TypeLit   = ArrayType | SliceType | MapType | StructType .
// ArrayType = "[" ( Expression | "..." ) "]" Type .
// SliceType = "[" "]" Type .
// MapType   = "map" "[" Type "]" Type .
func (p *parser) parseType() (int32, bool) {
	tok := p.tok()
	start := tok.Span.Start
	node := int32(0)
	switch tok.Kind {
	case Ident:
		if p.isWord(tok, "shared") && p.startsType(p.peek()) && p.peek().Kind != LeftParen {
			p.unsupported(tok.Span, "`shared` types")
			return 0, false
		}
		node = p.ident()
		if p.tok().Kind == Period && p.peek().Kind == Ident {
			span := source.Span{Start: start, End: p.peek().Span.End}
			p.unsupportedWithHelp(span, "types of other packages", []string{"this version of cb compiles one package, so every type is declared in the file itself"})
			return 0, false
		}
		if p.tok().Kind == LeftBracket && p.tok().Span.Start == p.previousEnd(0) {
			p.unsupported(p.group(), "type arguments")
			return 0, false
		}
	case LeftBracket:
		open := tok
		p.advance()
		p.parens++
		kind := NodeArrayType
		flag := uint8(0)
		length := int32(0)
		switch {
		case p.tok().Kind == RightBracket:
			kind = NodeSliceType
		case p.tok().Kind == Ellipsis && p.peek().Kind == RightBracket:
			flag = FlagEllipsis
			p.advance()
		default:
			outer := p.noLit
			p.noLit = false
			n, ok := p.expression("an array length")
			p.noLit = outer
			if !ok {
				return 0, false
			}
			length = n
			if p.tok().Kind != RightBracket {
				d := p.expected("`]`", "the array length is still open here")
				d.Related = []diag.Label{{Span: open.Span, Text: "the array type starts here"}}
				p.fail(d)
				p.abandon(open)
				return 0, false
			}
		}
		p.advance()
		p.parens--
		if !p.startsType(p.tok()) {
			what := "a slice"
			if kind == NodeArrayType {
				what = "an array"
			}
			d := p.expected("a type", "the element type of "+what+" goes here")
			d.Related = []diag.Label{{Span: source.Span{Start: start, End: p.previousEnd(start)}, Text: "this starts " + what + " type"}}
			p.fail(d)
			return 0, false
		}
		element, ok := p.parseType()
		if !ok {
			return 0, false
		}
		if kind == NodeSliceType {
			node = p.add(Node{Kind: kind, Span: p.span(start), A: element})
		} else {
			node = p.add(Node{Kind: kind, Flag: flag, Span: p.span(start), A: length, B: element})
		}
	case Map:
		p.advance()
		if p.tok().Kind != LeftBracket {
			d := p.expected("`[`", "`map` is followed by its key type in brackets")
			d.Help = []string{"a map type names the type of its keys and of its values, as in `map[string]int`"}
			p.fail(d)
			return 0, false
		}
		open := p.tok()
		p.advance()
		p.parens++
		key, ok := p.parseType()
		if !ok {
			return 0, false
		}
		if p.tok().Kind != RightBracket {
			d := p.expected("`]`", "the key type is still open here")
			d.Related = []diag.Label{{Span: open.Span, Text: "the key type starts here"}}
			p.fail(d)
			p.abandon(open)
			return 0, false
		}
		p.advance()
		p.parens--
		if !p.startsType(p.tok()) {
			d := p.expected("a type", "the type of the map's values goes here")
			d.Help = []string{"a map type names the type of its keys and of its values, as in `map[string]int`"}
			p.fail(d)
			return 0, false
		}
		value, ok := p.parseType()
		if !ok {
			return 0, false
		}
		node = p.add(Node{Kind: NodeMapType, Span: p.span(start), A: key, B: value})
	case Struct:
		s, ok := p.structType()
		if !ok {
			return 0, false
		}
		node = s
	case LeftParen:
		open := tok
		p.advance()
		p.parens++
		inner, ok := p.parseType()
		if !ok {
			return 0, false
		}
		if p.tok().Kind != RightParen {
			d := p.expected("`)`", "the parenthesis is still open here")
			d.Related = []diag.Label{{Span: open.Span, Text: "the parenthesis opens here"}}
			p.fail(d)
			p.abandon(open)
			return 0, false
		}
		p.advance()
		p.parens--
		node = p.add(Node{Kind: NodeParen, Span: p.span(start), A: inner})
	case Mul:
		p.unsupportedWithHelp(tok.Span, "pointer types (`*T`)", []string{
			"a method that changes its receiver declares it `inout`, as in `func (c inout Counter) Add(n int)`",
		})
		return 0, false
	case Func:
		p.unsupported(tok.Span, "function types")
		return 0, false
	case Interface:
		p.unsupported(tok.Span, "interface types")
		return 0, false
	case Chan, Arrow:
		p.unsupported(tok.Span, "channel types")
		return 0, false
	default:
		p.fail(p.expected("a type", "this cannot start a type"))
		return 0, false
	}
	if p.tok().Kind == Question {
		span := source.Span{Start: start, End: p.tok().Span.End}
		p.unsupportedWithHelp(span, "optional types (`T?`)", []string{
			"until then, say whether the value is there with a second value of type `bool`",
		})
		return 0, false
	}
	return node, true
}

// StructType    = "struct" "{" { FieldDecl ";" } "}" .
// FieldDecl     = IdentifierList Type | EmbeddedField .
// EmbeddedField = TypeName .
//
// The semicolon before the closing brace may be left out.
func (p *parser) structType() (int32, bool) {
	keyword := p.tok()
	start := keyword.Span.Start
	p.advance()
	if p.tok().Kind != LeftBrace {
		d := p.expected("`{`", "the fields of a struct type go between braces")
		if lineEnd(p.tok()) && p.peek().Kind == LeftBrace {
			d.Fixes = []diag.Fix{{
				Span:        source.Span{Start: keyword.Span.End, End: p.peek().Span.End},
				Replacement: " {",
				Text:        "move the `{` up",
			}}
		}
		p.fail(d)
		return 0, false
	}
	open := p.tok()
	p.advance()
	p.braces++
	fields := []int32{}
	for p.tok().Kind != RightBrace {
		tok := p.tok()
		if tok.Kind == Semicolon {
			p.advance()
			continue
		}
		if tok.Kind == EOF {
			p.fail(diag.Diagnostic{
				Code:    diag.UnexpectedToken,
				Message: "expected `}`, found end of file",
				Primary: diag.Label{Span: open.Span, Text: "this `{` has no matching `}`"},
				Help:    []string{"add `}` after the last field of the struct type"},
			})
			return 0, false
		}
		field, ok := p.field()
		if !ok {
			return 0, false
		}
		fields = append(fields, field)
		switch k := p.tok().Kind; {
		case k == Semicolon || k == RightBrace:
		case k == Comma:
			p.fail(diag.Diagnostic{
				Code:    diag.UnexpectedToken,
				Message: "the fields of a struct type are not separated by commas",
				Primary: diag.Label{Span: p.tok().Span, Text: "expected the end of the line or `;`"},
				Fixes:   []diag.Fix{{Span: p.tok().Span, Replacement: ";", Text: "write `;`, or start a new line"}},
			})
			return 0, false
		default:
			p.fail(p.expected("the end of the line", "each field is declared on a line of its own, or after `;`"))
			return 0, false
		}
	}
	p.advance()
	p.braces--
	return p.add(Node{Kind: NodeStructType, Span: p.span(start), A: p.addList(fields)}), true
}

func (p *parser) field() (int32, bool) {
	tok := p.tok()
	start := tok.Span.Start
	switch {
	case tok.Kind == Mul:
		p.unsupported(tok.Span, "pointer types (`*T`)")
		return 0, false
	case tok.Kind.IsKeyword():
		p.fail(diag.Diagnostic{
			Code:    diag.UnexpectedToken,
			Message: "`" + tok.Kind.String() + "` is a keyword and cannot be the name of a field",
			Primary: diag.Label{Span: tok.Span, Text: "expected the name of a field here"},
			Help:    []string{"keywords are reserved words of the language; choose another name"},
		})
		return 0, false
	case tok.Kind != Ident:
		p.fail(p.expected("a field", "a field is a name followed by its type, as in `count int`"))
		return 0, false
	}
	node := int32(0)
	if k := p.peek().Kind; k == Semicolon || k == RightBrace || k == String || k == Period {
		typ, ok := p.parseType()
		if !ok {
			return 0, false
		}
		node = p.add(Node{Kind: NodeField, Flag: FlagEmbedded, Span: p.span(start), A: p.addList([]int32{}), B: typ})
	} else {
		names, ok := p.identifierList("field")
		if !ok {
			return 0, false
		}
		if !p.startsType(p.tok()) {
			p.fail(p.expected("a type", "the type of the field goes here"))
			return 0, false
		}
		typ, ok := p.parseType()
		if !ok {
			return 0, false
		}
		node = p.add(Node{Kind: NodeField, Span: p.span(start), A: p.addList(names), B: typ})
	}
	if p.tok().Kind == String {
		p.unsupportedWithHelp(p.tok().Span, "struct tags", []string{"remove the tag: nothing can read it yet"})
		return 0, false
	}
	return node, true
}
