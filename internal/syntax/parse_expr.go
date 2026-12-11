package syntax

import (
	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/source"
)

// precedence returns the precedence of a binary operator, from 1 (`||`) to 5 (`*`), or 0
// for a token that is not a binary operator. The levels are Go's.
func precedence(k Kind) int {
	switch k {
	case LogicalOr:
		return 1
	case LogicalAnd:
		return 2
	case Equal, NotEqual, Less, LessEqual, Greater, GreaterEqual:
		return 3
	case Add, Sub, Or, Xor:
		return 4
	case Mul, Quo, Rem, Shl, Shr, And, AndNot:
		return 5
	}
	return 0
}

// startsExpression reports whether a token can begin an expression.
func (p *parser) startsExpression(tok Token) bool {
	switch tok.Kind {
	case Ident, Int, Float, Imaginary, Rune, String, LeftParen, LeftBracket, Map, Struct,
		Func, Chan, Interface, Add, Sub, Not, Xor, Mul, And, Arrow, Tilde:
		return true
	}
	return false
}

// Expression = UnaryExpr | Expression binary_op Expression .
//
// The argument says what the expression is, for the message when there is none.
func (p *parser) expression(what string) (int32, bool) {
	return p.binary(1, what)
}

// binary parses operators of at least the given precedence, by precedence climbing.
func (p *parser) binary(least int, what string) (int32, bool) {
	left, ok := p.unary(what)
	if !ok {
		return 0, false
	}
	for {
		op := p.tok()
		level := precedence(op.Kind)
		if level < least || level == 0 {
			return left, true
		}
		p.advance()
		if !p.startsExpression(p.tok()) {
			p.valueAfter(op)
			return 0, false
		}
		right, ok := p.binary(level+1, "an expression")
		if !ok {
			return 0, false
		}
		span := source.Span{Start: p.start(left), End: p.tree.Nodes[right].Span.End}
		left = p.add(Node{Kind: NodeBinary, Op: op.Kind, Span: span, A: left, B: right})
	}
}

// UnaryExpr = PrimaryExpr | unary_op UnaryExpr .
func (p *parser) unary(what string) (int32, bool) {
	tok := p.tok()
	switch tok.Kind {
	case Add, Sub, Not, Xor:
		p.advance()
		if !p.startsExpression(p.tok()) {
			p.valueAfter(tok)
			return 0, false
		}
		operand, ok := p.unary("an expression")
		if !ok {
			return 0, false
		}
		span := source.Span{Start: tok.Span.Start, End: p.tree.Nodes[operand].Span.End}
		return p.add(Node{Kind: NodeUnary, Op: tok.Kind, Span: span, A: operand}), true
	case And:
		p.unsupported(tok.Span, "borrows (`&x`)")
		return 0, false
	case Mul:
		p.unsupported(tok.Span, "pointers (`*p`)")
		return 0, false
	case Arrow:
		p.unsupported(tok.Span, "channel operations")
		return 0, false
	case Tilde:
		p.fail(diag.Diagnostic{
			Code:    diag.UnexpectedToken,
			Message: "`~` is not an operator on values",
			Primary: diag.Label{Span: tok.Span, Text: "expected " + what},
			Notes:   []string{"the operator that inverts every bit of an integer is `^`, as in `^x`"},
			Fixes:   []diag.Fix{{Span: tok.Span, Replacement: "^", Text: "write `^`"}},
		})
		return 0, false
	}
	return p.primary(what)
}

// PrimaryExpr = Operand | Conversion | PrimaryExpr Selector | PrimaryExpr Index |
//
//	PrimaryExpr Slice | PrimaryExpr Arguments .
//
// Operand     = Literal | OperandName | "(" Expression ")" .
// Literal     = BasicLit | CompositeLit .
// BasicLit    = int_lit | float_lit | rune_lit | string_lit .
// OperandName = identifier .
// Conversion  = Type "(" Expression [ "," ] ")" .
// Selector    = "." identifier .
// Index       = "[" Expression "]" .
// Slice       = "[" [ Expression ] ":" [ Expression ] "]" .
//
// A conversion is parsed as a call whose function is a type.
func (p *parser) primary(what string) (int32, bool) {
	tok := p.tok()
	node := int32(0)
	switch tok.Kind {
	case Ident:
		node = p.ident()
	case Int:
		p.advance()
		node = p.add(Node{Kind: NodeInt, Span: tok.Span})
	case Float:
		p.advance()
		node = p.add(Node{Kind: NodeFloat, Span: tok.Span})
	case Rune:
		p.advance()
		node = p.add(Node{Kind: NodeRune, Span: tok.Span})
	case String:
		p.advance()
		node = p.add(Node{Kind: NodeString, Span: tok.Span})
	case Imaginary:
		p.unsupported(tok.Span, "complex numbers")
		return 0, false
	case LeftParen:
		p.advance()
		p.parens++
		outer := p.noLit
		p.noLit = false
		inner, ok := p.expression("an expression")
		p.noLit = outer
		if !ok {
			return 0, false
		}
		if p.tok().Kind != RightParen {
			d := p.expected("`)`", "the parenthesis is still open here")
			d.Related = []diag.Label{{Span: tok.Span, Text: "the parenthesis opens here"}}
			p.fail(d)
			p.abandon(tok)
			return 0, false
		}
		p.advance()
		p.parens--
		node = p.add(Node{Kind: NodeParen, Span: p.span(tok.Span.Start), A: inner})
	case LeftBracket, Map, Struct:
		typ, ok := p.parseType()
		if !ok {
			return 0, false
		}
		node = typ
	case Func:
		p.unsupportedWithHelp(tok.Span, "function literals", []string{"declare the function at the top level of the file and use its name"})
		return 0, false
	case Chan:
		p.unsupported(tok.Span, "channel types")
		return 0, false
	case Interface:
		p.unsupported(tok.Span, "interface types")
		return 0, false
	default:
		d := p.expected(what, "this cannot start "+what)
		switch tok.Kind {
		case Range:
			d.Primary.Text = "`range` can only stand in the header of a `for` statement"
			d.Help = []string{"to loop over the elements, write `for i, v := range x { ... }`"}
		case Case, Default:
			d.Primary.Text = "`" + tok.Kind.String() + "` can only stand in the body of a `switch` statement"
		case Else:
			d.Primary.Text = "`else` can only follow the `}` that ends the block of an `if`"
		}
		p.fail(d)
		return 0, false
	}
	for {
		tok := p.tok()
		ok := true
		switch {
		case tok.Kind == LeftParen:
			node, ok = p.arguments(node)
		case tok.Kind == Period:
			node, ok = p.selector(node)
		case tok.Kind == LeftBracket:
			node, ok = p.index(node)
		case tok.Kind == LeftBrace && p.literalType(node):
			node, ok = p.literalValue(node)
		case tok.Kind == LeftBrace && p.tree.Nodes[node].Kind == NodeIdent && p.literalInHeader(node, false):
			ok = false
		case tok.Kind == Float && tok.Span.Start == p.previousEnd(0) && p.file.Text[tok.Span.Start] == '.':
			// `p.1` reaches the parser as the name `p` and the number `.1`.
			p.fail(diag.Diagnostic{
				Code:    diag.UnexpectedToken,
				Message: "expected a name after `.`, found a number",
				Primary: diag.Label{Span: tok.Span, Text: "a field or method is selected by its name"},
			})
			ok = false
		case tok.Kind == Question:
			p.unsupported(tok.Span, "`?` expressions")
			ok = false
		case p.isWord(tok, "or"):
			// Two operands never stand side by side, so after an operand this is the
			// keyword and not a name.
			p.unsupported(tok.Span, "`or` expressions")
			ok = false
		default:
			return node, true
		}
		if !ok {
			return 0, false
		}
	}
}

func (p *parser) selector(operand int32) (int32, bool) {
	dot := p.tok()
	next := p.peek()
	switch {
	case next.Kind == LeftParen && p.peekAt(2).Kind == Type:
		p.unsupported(source.Span{Start: dot.Span.Start, End: p.peekAt(2).Span.End}, "type switches")
		return 0, false
	case next.Kind == LeftParen:
		p.unsupported(source.Span{Start: dot.Span.Start, End: next.Span.End}, "type assertions")
		return 0, false
	case next.Kind != Ident:
		p.advance()
		d := p.expected("a name after `.`", "the name of a field or method goes here")
		d.Related = []diag.Label{{Span: dot.Span, Text: "this `.` selects a field or a method"}}
		p.fail(d)
		return 0, false
	}
	p.advance()
	name := p.ident()
	span := source.Span{Start: p.start(operand), End: next.Span.End}
	return p.add(Node{Kind: NodeSelector, Span: span, A: operand, B: name}), true
}

func (p *parser) index(operand int32) (int32, bool) {
	open := p.tok()
	p.advance()
	p.parens++
	outer := p.noLit
	p.noLit = false
	low := int32(0)
	high := int32(0)
	window := false
	ok := true
	if p.tok().Kind != Colon {
		low, ok = p.expression("an index")
	}
	if ok && p.tok().Kind == Colon {
		window = true
		p.advance()
		if k := p.tok().Kind; k != RightBracket && k != Colon {
			high, ok = p.expression("an index")
		}
		if ok && p.tok().Kind == Colon {
			p.unsupportedWithHelp(p.tok().Span, "slices with three indices (`s[a:b:c]`)", []string{
				"write `s[a:b]`; a window never has spare capacity, so there is nothing for the third index to limit",
			})
			ok = false
		}
	}
	p.noLit = outer
	if !ok {
		return 0, false
	}
	if p.tok().Kind != RightBracket {
		d := p.expected("`]`", "the index is still open here")
		d.Related = []diag.Label{{Span: open.Span, Text: "the index opens here"}}
		p.fail(d)
		p.abandon(open)
		return 0, false
	}
	p.advance()
	p.parens--
	span := p.span(p.start(operand))
	if window {
		return p.add(Node{Kind: NodeSlice, Span: span, A: operand, B: low, C: high}), true
	}
	return p.add(Node{Kind: NodeIndex, Span: span, A: operand, B: low}), true
}

// literalType reports whether a `{` after this operand opens a composite literal. After
// a type it always does. After a name it does too, except in the header of an `if`,
// `for` or `switch`, where the `{` opens the statement's block.
func (p *parser) literalType(operand int32) bool {
	switch p.tree.Nodes[operand].Kind {
	case NodeArrayType, NodeSliceType, NodeMapType, NodeStructType:
		return true
	case NodeIdent:
		return !p.noLit
	}
	return false
}

// literalInHeader looks at a `{` that follows a name in the header of an `if`, `for` or
// `switch` statement, where it opens the statement's block. When what follows the
// matching `}` shows that a composite literal was meant, it reports that and says how to
// write it. afterStatement is set when the header so far is a statement, which a block
// cannot follow; then a `;` after the `}` is a sign too.
func (p *parser) literalInHeader(name int32, afterStatement bool) bool {
	if !p.noLit {
		return false
	}
	depth := 0
	end := -1
	for i := p.pos; i < len(p.toks) && end < 0; i++ {
		switch p.toks[i].Kind {
		case EOF:
			return false
		case LeftBrace, LeftParen, LeftBracket:
			depth++
		case RightBrace, RightParen, RightBracket:
			depth--
			if depth == 0 {
				end = i
			}
		}
	}
	if end < 0 || p.toks[end].Kind != RightBrace {
		return false
	}
	next := p.toks[end+1]
	meant := next.Kind == LeftBrace || next.Kind == Period || precedence(next.Kind) > 0 ||
		(afterStatement && written(next))
	if !meant {
		return false
	}
	span := source.Span{Start: p.start(name), End: p.toks[end].Span.End}
	p.fail(diag.Diagnostic{
		Code:    diag.UnexpectedToken,
		Message: "a composite literal that starts with a type name needs parentheses here",
		Primary: diag.Label{Span: span, Text: "this literal stands in the header of a statement"},
		Notes:   []string{"in the header of an `if`, `for` or `switch` statement, a `{` after a name opens the block of the statement"},
		Fixes: []diag.Fix{{
			Span:        span,
			Replacement: "(" + p.file.Slice(span) + ")",
			Text:        "put the literal in parentheses",
		}},
	})
	return true
}

// CompositeLit = LiteralType LiteralValue .
// LiteralType  = TypeName | ArrayType | SliceType | MapType | StructType .
// LiteralValue = "{" [ ElementList [ "," ] ] "}" .
// ElementList  = KeyedElement { "," KeyedElement } .
// KeyedElement = [ Key ":" ] Element .
// Key          = Expression | LiteralValue .
// Element      = Expression | LiteralValue .
//
// typ is 0 for a value inside another literal, whose type is left out.
func (p *parser) literalValue(typ int32) (int32, bool) {
	open := p.tok()
	start := open.Span.Start
	if typ != 0 {
		start = p.start(typ)
	}
	p.advance()
	p.braces++
	outer := p.noLit
	p.noLit = false
	elements := []int32{}
	for p.tok().Kind != RightBrace {
		element, ok := p.element()
		if !ok {
			return 0, false
		}
		if p.tok().Kind == Colon {
			colon := p.tok()
			p.advance()
			if !p.valueAfter(colon) {
				return 0, false
			}
			value, ok := p.element()
			if !ok {
				return 0, false
			}
			span := source.Span{Start: p.start(element), End: p.tree.Nodes[value].Span.End}
			element = p.add(Node{Kind: NodeKeyValue, Span: span, A: element, B: value})
		}
		elements = append(elements, element)
		if !p.separator(open, "composite literal", "element", RightBrace) {
			return 0, false
		}
	}
	p.noLit = outer
	p.advance()
	p.braces--
	return p.add(Node{Kind: NodeCompositeLit, Span: p.span(start), A: typ, B: p.addList(elements)}), true
}

func (p *parser) element() (int32, bool) {
	if p.tok().Kind == LeftBrace {
		return p.literalValue(0)
	}
	return p.expression("an expression")
}

// Arguments = "(" [ ExpressionList [ "..." ] [ "," ] ] ")" .
//
// A type may stand where an expression is expected, as in `make([]int, 3)`.
func (p *parser) arguments(callee int32) (int32, bool) {
	open := p.tok()
	p.advance()
	p.parens++
	outer := p.noLit
	p.noLit = false
	args := []int32{}
	flag := uint8(0)
	for p.tok().Kind != RightParen {
		arg, ok := p.expression("an expression")
		if !ok {
			return 0, false
		}
		args = append(args, arg)
		if p.tok().Kind == Ellipsis {
			dots := p.tok()
			flag = FlagVariadic
			p.advance()
			if p.tok().Kind == Comma {
				p.advance()
			}
			if p.tok().Kind != RightParen {
				d := p.expected("`)`", "nothing can follow the argument that is spread")
				d.Related = []diag.Label{{Span: dots.Span, Text: "`...` spreads the last argument"}}
				p.fail(d)
				return 0, false
			}
			break
		}
		if !p.separator(open, "argument list", "argument", RightParen) {
			return 0, false
		}
	}
	p.noLit = outer
	end := p.tok().Span.End
	p.advance()
	p.parens--
	span := source.Span{Start: p.start(callee), End: end}
	return p.add(Node{Kind: NodeCall, Flag: flag, Span: span, A: callee, B: p.addList(args)}), true
}
