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

// UnaryExpr = OrExpr | unary_op UnaryExpr .
// OrExpr    = PrimaryExpr { "or" OrHandler } .
// OrHandler = "return" | [ identifier ] Block .
//
// `or` handles the primary expression on its left and binds tighter than every
// operator, the prefix operators included: in `-count(k) or { 0 }` the `-` negates
// what the `or` yields. A handler always shows where it ends, so `or` can stand inside
// any expression. Two operands never stand side by side, so after an operand `or` is
// the keyword and not a name.
func (p *parser) unary(what string) (int32, bool) {
	node, ok := p.prefixed(what)
	if !ok {
		return 0, false
	}
	for p.isWord(p.tok(), "or") {
		p.mark(ClassAbsence)
		node, ok = p.orHandler(node)
		if !ok {
			return 0, false
		}
	}
	return node, true
}

func (p *parser) orHandler(operand int32) (int32, bool) {
	keyword := p.tok()
	start := p.start(operand)
	p.advance()
	tok := p.tok()
	switch {
	case tok.Kind == Return:
		p.advance()
		if next := p.tok(); p.startsExpression(next) && precedence(next.Kind) == 0 {
			end := next.Span.End
			for i := p.pos; i < len(p.toks) && p.toks[i].Kind != Semicolon && p.toks[i].Kind != EOF; i++ {
				end = p.toks[i].Span.End
			}
			rest := source.Span{Start: tok.Span.Start, End: end}
			d := diag.Diagnostic{
				Code:    diag.UnexpectedToken,
				Message: "`or return` takes no value",
				Primary: diag.Label{Span: next.Span, Text: "expected the end of the expression here"},
				Related: []diag.Label{{Span: source.Span{Start: keyword.Span.Start, End: tok.Span.End}, Text: "`or return` passes the error, or the absence, on to the caller as it is"}},
			}
			if p.parens == 0 && p.braces == 0 && !p.noLit {
				d.Fixes = []diag.Fix{{Span: rest, Replacement: "{ " + p.file.Slice(rest) + " }", Text: "to return something else, use a block"}}
			} else {
				d.Help = []string{"to return something else, use a block: `or { return ... }`"}
			}
			p.fail(d)
			return 0, false
		}
		handler := p.add(Node{Kind: NodeReturn, Span: tok.Span, A: p.addList([]int32{})})
		return p.add(Node{Kind: NodeOr, Span: p.span(start), A: operand, C: handler}), true
	case tok.Kind == LeftBrace:
		handler := p.handlerBlock()
		return p.add(Node{Kind: NodeOr, Span: p.span(start), A: operand, C: handler}), true
	case tok.Kind == Ident && p.peek().Kind == LeftBrace:
		name := p.ident()
		handler := p.handlerBlock()
		return p.add(Node{Kind: NodeOr, Span: p.span(start), A: operand, B: name, C: handler}), true
	}
	d := p.expected("`return` or a block after `or`", "what to do when the value is missing goes here")
	d.Related = []diag.Label{{Span: keyword.Span, Text: "`or` is followed by `return`, by `{ ... }`, or by a name for the error and `{ ... }`"}}
	switch tok.Kind {
	case Ident, Int, Float, Rune, String:
		end, whole := p.operandEnd()
		rest := source.Span{Start: tok.Span.Start, End: end}
		switch {
		case tok.Kind == Ident && p.peek().Kind == Ident && p.peekAt(2).Kind == LeftBrace:
			d.Help = []string{"the block of an `or` can name one thing, the error: `or e { ... }`"}
		case whole && p.isWord(tok, "panic") && p.peek().Kind == LeftParen:
			d.Fixes = []diag.Fix{{Span: rest, Replacement: "{ " + p.file.Slice(rest) + " }", Text: "put the call in a block"}}
		case whole:
			d.Fixes = []diag.Fix{{Span: rest, Replacement: "{ " + p.file.Slice(rest) + " }", Text: "a fallback value goes in braces"}}
		default:
			d.Help = []string{"a fallback value goes in braces, as in `or { 0 }`"}
		}
	case Break, Continue:
		d.Fixes = []diag.Fix{{Span: tok.Span, Replacement: "{ " + tok.Kind.String() + " }", Text: "put the `" + tok.Kind.String() + "` in a block"}}
	default:
		if p.startsExpression(tok) {
			d.Help = []string{"a fallback value goes in braces, as in `or { 0 }`"}
		}
	}
	p.fail(d)
	return 0, false
}

// operandEnd looks ahead over an operand written without operators, such as `0`,
// `cfg.limit` or `other(k)`, starting at the current token. It returns where the
// operand ends and whether the expression around it ends there too.
func (p *parser) operandEnd() (int, bool) {
	i := p.pos + 1
	for i < len(p.toks) {
		k := p.toks[i].Kind
		if k == Period && i+1 < len(p.toks) && p.toks[i+1].Kind == Ident {
			i += 2
			continue
		}
		if k != LeftParen && k != LeftBracket {
			break
		}
		depth := 0
		closed := false
		for j := i; j < len(p.toks) && !closed; j++ {
			switch p.toks[j].Kind {
			case LeftParen, LeftBracket, LeftBrace:
				depth++
			case RightParen, RightBracket, RightBrace:
				depth--
				if depth == 0 {
					closed = true
					i = j + 1
				}
			case EOF:
				return p.toks[p.pos].Span.End, false
			}
		}
		if !closed {
			return p.toks[p.pos].Span.End, false
		}
	}
	end := p.toks[i-1].Span.End
	if i >= len(p.toks) {
		return end, true
	}
	k := p.toks[i].Kind
	return end, k == Semicolon || k == RightParen || k == Comma || k == RightBracket || k == RightBrace || k == EOF
}

// handlerBlock parses the block of an `or`, or the body of a function literal. The block
// is a statement list like any other, so what the expression around it has open is set
// aside and put back.
func (p *parser) handlerBlock() int32 {
	parens, braces, noLit := p.parens, p.braces, p.noLit
	block := p.block()
	if !p.quiet {
		p.parens, p.braces, p.noLit = parens, braces, noLit
	}
	return block
}

// prefixed parses a prefix operator with its operand, or a primary expression. The
// operand of a prefix operator is a unary expression with the `or` that follows it.
func (p *parser) prefixed(what string) (int32, bool) {
	tok := p.tok()
	switch tok.Kind {
	case Add, Sub, Not, Xor, And, Mul:
		// `&` borrows a place and `*` reaches what a pointer owns. Before an `or` or a type
		// assertion, `&` borrows what that form takes out of its operand.
		if tok.Kind == And {
			p.mark(ClassBorrow)
		}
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
//	PrimaryExpr Slice | PrimaryExpr Arguments | PrimaryExpr TypeAssertion .
//
// TypeAssertion = "." "(" PlainType ")" .
//
// Operand     = Literal | OperandName | "(" Expression ")" .
// Literal     = BasicLit | CompositeLit | FunctionLit .
// BasicLit    = int_lit | float_lit | rune_lit | string_lit .
// OperandName = identifier .
// Conversion  = PlainType "(" Expression [ "," ] ")" .
// Selector    = "." identifier .
// Index       = "[" Expression "]" .
// Slice       = "[" [ Expression ] ":" [ Expression ] "]" .
//
// A conversion is parsed as a call whose function is a type. The `?` of an optional type
// follows its operand like the other suffixes, as in `int?(n)`.
func (p *parser) primary(what string) (int32, bool) {
	tok := p.tok()
	node := int32(0)
	switch tok.Kind {
	case Ident:
		if p.isWord(tok, "mutating") && p.peek().Kind == Func {
			typ, ok := p.mutatingType()
			if !ok {
				return 0, false
			}
			node = typ
			break
		}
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
	case LeftBracket, Map, Struct, Interface:
		typ, ok := p.coreType()
		if !ok {
			return 0, false
		}
		node = typ
	case Func:
		lit, ok := p.funcLit()
		if !ok {
			return 0, false
		}
		node = lit
	case Chan:
		p.unsupported(tok.Span, "channel types")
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
			k := p.tree.Nodes[node].Kind
			passes := tok.Span.Start == p.previousEnd(0) && (k == NodeCall || k == NodeIndex || k == NodeSlice || k == NodeTypeAssert)
			if next := p.peek(); !passes && p.startsExpression(next) && next.Kind != LeftParen {
				p.fail(diag.Diagnostic{
					Code:    diag.UnexpectedToken,
					Message: "comeback has no `? :` operator",
					Primary: diag.Label{Span: tok.Span, Text: "after a value, `?` can only make an optional type, as in `int?(n)`"},
					Help:    []string{"choose between two values with `if` and `else`"},
				})
				ok = false
				break
			}
			if next := p.peek(); next.Kind == Period && next.Span.Start == tok.Span.End {
				p.fail(diag.Diagnostic{
					Code:    diag.UnexpectedToken,
					Message: "comeback has no `?.` operator",
					Primary: diag.Label{Span: source.Span{Start: tok.Span.Start, End: next.Span.End}, Text: "a field or a method is selected from a value that is there"},
					Notes:   []string{"a value that may be missing is handled before it is used: `or return` passes the absence on to the caller, `or { ... }` gives a value to use in its place, and `if v := x { ... }` runs only when the value is there"},
				})
				ok = false
				break
			}
			if passes {
				d := diag.Diagnostic{
					Code:    diag.UnexpectedToken,
					Message: "`?` does not pass an error on in comeback",
					Primary: diag.Label{Span: tok.Span, Text: "`?` only makes an optional type, as in `int?`"},
					Notes:   []string{"a value that may be missing, or an error, is handled with `or`: `or return` passes it on to the caller, and `or { ... }` handles it here"},
				}
				if next := p.peek().Kind; next == Semicolon || next == RightParen || next == Comma || next == RightBracket || next == RightBrace {
					d.Fixes = []diag.Fix{{Span: tok.Span, Replacement: " or return", Text: "write `or return`"}}
				}
				p.fail(d)
				ok = false
				break
			}
			if p.peek().Kind == LeftBrace && !p.noLit && (k == NodeSliceType || k == NodeArrayType || k == NodeMapType) {
				// `[]int?{1, none}`: the `?` makes the whole slice optional.
				what, lead, elem := "slice", "a slice", p.tree.Nodes[node].A
				switch k {
				case NodeArrayType:
					what, lead, elem = "array", "an array", p.tree.Nodes[node].B
				case NodeMapType:
					what, lead, elem = "map", "a map", p.tree.Nodes[node].B
				}
				text := p.file.Text
				inner := text[p.start(elem):p.tree.Nodes[elem].Span.End]
				p.fail(diag.Diagnostic{
					Code:    diag.UnexpectedToken,
					Message: "`" + text[p.start(node):tok.Span.End] + "` is an optional " + what + ", and a literal builds the " + what + " itself",
					Primary: diag.Label{Span: tok.Span, Text: "`?` applies to the whole type on its left"},
					Fixes: []diag.Fix{{
						Span:        source.Span{Start: p.start(elem), End: tok.Span.End},
						Replacement: "(" + inner + "?)",
						Text:        "for " + lead + " of optional values, put the element type in parentheses",
					}},
				})
				ok = false
				break
			}
			p.mark(ClassOptional)
			p.advance()
			node = p.add(Node{Kind: NodeOptionalType, Span: p.span(p.start(node)), A: node})
		default:
			return node, true
		}
		if !ok {
			return 0, false
		}
	}
}

// mutatingType parses `mutating func(...)` where an operand is expected, as in the
// conversion `(mutating func() int)(f)`. The word belongs to a type: whether a function
// literal changes what it captured is read from its body, so a literal with the word is
// an error.
func (p *parser) mutatingType() (int32, bool) {
	word := p.tok()
	p.mark(ClassOwnership)
	p.advance()
	node, ok := p.funcLit()
	if !ok {
		return 0, false
	}
	if p.tree.Nodes[node].Kind == NodeFuncLit {
		p.fail(diag.Diagnostic{
			Code:    diag.UnexpectedToken,
			Message: "a function literal is not written with `mutating`",
			Primary: diag.Label{Span: word.Span, Text: "the word belongs to a function type"},
			Notes:   []string{"whether a function literal may change what it captured is read from its body: one that assigns a variable of the function around it, or lends one for writing, is a `mutating func`, and every other one is a `func`"},
			Fixes:   []diag.Fix{{Span: source.Span{Start: word.Span.Start, End: p.tree.Nodes[node].Span.Start}, Replacement: "", Text: "remove the word"}},
		})
		return 0, false
	}
	p.tree.Nodes[node].Flag |= FlagMutating
	p.tree.Nodes[node].Span.Start = word.Span.Start
	return node, true
}

// FunctionLit = "func" Signature Block .
//
// Without a body it is a function type, which may stand where a type is an argument.
func (p *parser) funcLit() (int32, bool) {
	keyword := p.tok()
	start := keyword.Span.Start
	p.advance()
	if name := p.tok(); name.Kind == Ident && p.peek().Kind == LeftParen {
		p.fail(diag.Diagnostic{
			Code:    diag.UnexpectedToken,
			Message: "a function literal has no name",
			Primary: diag.Label{Span: name.Span, Text: "expected `(` here"},
			Notes:   []string{"a function written inside an expression is a value; it gets a name from the variable it is assigned to"},
			Fixes:   []diag.Fix{{Span: source.Span{Start: keyword.Span.End, End: name.Span.End}, Replacement: "", Text: "remove the name"}},
		})
		return 0, false
	}
	if p.tok().Kind != LeftParen {
		d := p.expected("`(`", "the parameters of the function go here")
		d.Related = []diag.Label{{Span: keyword.Span, Text: "`func` starts a function literal, as in `func(x int) int { return x + 1 }`"}}
		if p.tok().Kind == LeftBrace {
			after := keyword.Span.End
			d.Fixes = []diag.Fix{{Span: source.Span{Start: after, End: after}, Replacement: "()", Text: "a function without parameters has an empty list"}}
		}
		p.fail(d)
		return 0, false
	}
	signature, _, ok := p.signature()
	if !ok {
		return 0, false
	}
	if !p.openBrace(start, "a function literal", "its signature", "expression") {
		return p.add(Node{Kind: NodeFuncType, Span: p.span(start), B: signature}), true
	}
	body := p.handlerBlock()
	return p.add(Node{Kind: NodeFuncLit, Span: p.span(start), B: signature, C: body}), true
}

func (p *parser) selector(operand int32) (int32, bool) {
	dot := p.tok()
	next := p.peek()
	switch {
	case next.Kind == LeftParen:
		p.advance()
		p.advance()
		p.parens++
		typ := int32(0)
		if p.tok().Kind == Type {
			p.advance()
		} else {
			if !p.startsType(p.tok()) {
				d := p.expected("a type", "the type the value is tested for goes here")
				d.Related = []diag.Label{{Span: source.Span{Start: dot.Span.Start, End: next.Span.End}, Text: "`.(` starts a type assertion, as in `x.(Circle)`"}}
				p.fail(d)
				return 0, false
			}
			t, ok := p.plainType()
			if !ok {
				return 0, false
			}
			typ = t
		}
		if p.tok().Kind != RightParen {
			d := p.expected("`)`", "the type assertion is still open here")
			d.Related = []diag.Label{{Span: next.Span, Text: "the type assertion opens here"}}
			p.fail(d)
			p.abandon(next)
			return 0, false
		}
		p.advance()
		p.parens--
		return p.add(Node{Kind: NodeTypeAssert, Span: p.span(p.start(operand)), A: operand, B: typ}), true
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
			// Go's `s[a:b:c]`, which comeback does not have.
			colon := p.tok()
			p.advance()
			if p.tok().Kind != RightBracket {
				_, ok = p.expression("an index")
			}
			if ok {
				third := source.Span{Start: colon.Span.Start, End: p.previousEnd(colon.Span.End)}
				p.failParsed(diag.Diagnostic{
					Code:    diag.UnexpectedToken,
					Message: "a slice expression has two indices, not three",
					Primary: diag.Label{Span: third, Text: "comeback has no `s[a:b:c]`"},
					Notes:   []string{"in Go the third index limits the capacity of the result; in comeback `s[a:b]` is a window, which never has spare capacity, so there is nothing to limit"},
					Fixes:   []diag.Fix{{Span: third, Replacement: "", Text: "remove the third index"}},
				})
				ok = false
			}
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
	case NodeSelector:
		// A type of another package: `shapes.Point{1, 2}`.
		return !p.noLit && p.tree.Nodes[p.tree.Nodes[operand].A].Kind == NodeIdent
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
		(afterStatement && written(next) && p.headerGoesOn(end+2))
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

// headerGoesOn reports whether the tokens from i on read as the rest of a header: an
// expression and then the `{` of a block, on the same line. A statement written after
// `if v := o { ... };` on one line starts with a keyword or has no block.
func (p *parser) headerGoesOn(i int) bool {
	switch p.toks[i].Kind {
	case Break, Continue, Defer, Fallthrough, For, Go, Goto, If, Return, Select, Switch, Var, Const, Type:
		return false
	}
	depth := 0
	for ; i < len(p.toks); i++ {
		switch p.toks[i].Kind {
		case EOF, Semicolon:
			return false
		case LeftBrace:
			if depth == 0 {
				return true
			}
			depth++
		case LeftParen, LeftBracket:
			depth++
		case RightBrace, RightParen, RightBracket:
			depth--
			if depth < 0 {
				return false
			}
		}
	}
	return false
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
	flag := uint16(0)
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
