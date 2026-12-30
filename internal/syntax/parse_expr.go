package syntax

import (
	"strings"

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
		Func, Chan, Interface, Add, Sub, Not, Xor, Mul, And, Arrow, Tilde, Go:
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
			p.noValueAfter(op)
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

// UnaryExpr      = OrExpr | unary_op UnaryExpr .
// OrExpr         = ( PrimaryExpr | ReceiveExpr | GoExpr ) { "or" OrHandler } .
// ReceiveExpr    = "<-" ChannelOperand .
// ChannelOperand = PrimaryExpr | ReceiveExpr | GoExpr | unary_op ChannelOperand .
// GoExpr         = "go" PrimaryExpr .
// OrHandler      = "return" | BreakStmt | ContinueStmt | [ identifier ] OrBlock .
// OrBlock        = "{" StatementList [ OrValues [ ";" ] ] "}" .
// OrValues       = Expression "," ExpressionList .
//
// `or` handles the primary expression on its left and binds tighter than every
// operator, the prefix operators included: in `-count(k) or { 0 }` the `-` negates
// what the `or` yields. Only a receive and a `go` are handled as a whole: in `<-ch or return` the `or`
// handles what is received. A handler always shows where it ends, so `or` can stand inside
// any expression. Two operands never stand side by side, so after an operand `or` is
// the keyword and not a name. A binary operator does not follow a handler without braces: in
// `x or return -3` the `-` would come between two values, and reads as what is returned.
func (p *parser) unary(what string) (int32, bool) {
	node, ok := p.prefixed(what, false)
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
		if p.operatorBehind(start, tok) {
			return 0, false
		}
		handler := p.add(Node{Kind: NodeReturn, Span: tok.Span, A: p.addList([]int32{})})
		return p.add(Node{Kind: NodeOr, Span: p.span(start), A: operand, C: handler}), true
	case tok.Kind == Break, tok.Kind == Continue:
		// `x or break outer` is `x or { break outer }`.
		kind := NodeBreak
		if tok.Kind == Continue {
			kind = NodeContinue
		}
		p.advance()
		label := int32(0)
		if next := p.tok(); next.Kind == Ident && !p.isWord(next, "or") {
			label = p.ident()
		}
		if p.operatorBehind(start, tok) {
			return 0, false
		}
		at := p.span(tok.Span.Start)
		leave := p.add(Node{Kind: kind, Span: at, A: label})
		handler := p.add(Node{Kind: NodeBlock, Span: at, A: p.addList([]int32{leave})})
		return p.add(Node{Kind: NodeOr, Span: p.span(start), A: operand, C: handler}), true
	case tok.Kind == LeftBrace:
		p.ofOr = true
		handler := p.handlerBlock()
		return p.add(Node{Kind: NodeOr, Span: p.span(start), A: operand, C: handler}), true
	case tok.Kind == Ident && p.peek().Kind == LeftBrace:
		name := p.ident()
		p.ofOr = true
		handler := p.handlerBlock()
		return p.add(Node{Kind: NodeOr, Span: p.span(start), A: operand, B: name, C: handler}), true
	}
	d := p.expected("`return`, `break`, `continue` or a block after `or`", "what to do when the value is missing goes here")
	d.Related = []diag.Label{{Span: keyword.Span, Text: "`or` is followed by `return`, `break` or `continue`, by `{ ... }`, or by a name for the error and `{ ... }`"}}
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
	default:
		if p.startsExpression(tok) {
			d.Help = []string{"a fallback value goes in braces, as in `or { 0 }`"}
		}
	}
	p.fail(d)
	return 0, false
}

// returnsNothing reports whether a signature has neither a result nor an error.
func (p *parser) returnsNothing(signature int32) bool {
	sig := p.tree.Nodes[signature]
	return p.tree.ListLen(sig.B) == 0 && sig.C == 0
}

// mayStart reports whether a binary operator, the current token, may be the start of a value: there
// is no value of a number, a string or a character that `*` or `&` would lead to, and a string has no
// sign.
func (p *parser) mayStart(op Token) bool {
	switch next := p.peek().Kind; next {
	case Int, Float, Imaginary, Rune:
		return op.Kind != Mul && op.Kind != And && p.startsExpression(op)
	case String:
		return false
	}
	return p.startsExpression(op)
}

// operatorBehind reports a binary operator right behind a handler without braces, which is the
// current token then. start is where the operand of the `or` starts, and word is the `return`,
// `break` or `continue`. What was meant is not known, so each reading is offered: the one whose
// spacing the program has comes first.
func (p *parser) operatorBehind(start int, word Token) bool {
	op := p.tok()
	if precedence(op.Kind) == 0 {
		return false
	}
	handled := p.span(start)
	name := p.file.Slice(word.Span)
	sign := p.file.Slice(op.Span)
	d := diag.Diagnostic{
		Code:    diag.UnexpectedToken,
		Message: "`" + sign + "` cannot follow `or " + name + "` directly",
		Primary: diag.Label{Span: op.Span, Text: "this operator would go on with the value that the `or` hands on"},
	}
	whole := diag.Fix{Span: handled, Replacement: "(" + p.file.Slice(handled) + ")", Text: "to go on with the value, put parentheses around the `or`"}
	if word.Kind != Return || p.noResult || !p.mayStart(op) {
		d.Fixes = []diag.Fix{whole}
		if word.Kind == Return && p.noResult && p.mayStart(op) {
			d.Notes = []string{"the function has no result, so its `return` gives no value"}
		}
		p.fail(d)
		return true
	}
	// Up to the end of the expression, wherever it stands.
	end, depth := op.Span.End, 0
	for i := p.pos; i < len(p.toks) && depth >= 0; i++ {
		switch k := p.toks[i].Kind; k {
		case LeftParen, LeftBracket, LeftBrace:
			if depth++; k == LeftBrace && depth == 1 && p.noLit {
				depth = -1 // the block of an `if`, a `for` or a `switch`
			}
		case RightParen, RightBracket, RightBrace:
			depth--
		case Comma, Colon, Semicolon:
			if depth == 0 {
				depth = -1
			}
		case EOF:
			depth = -1
		}
		if depth >= 0 {
			end = p.toks[i].Span.End
		}
	}
	value := p.file.Slice(source.Span{Start: op.Span.Start, End: end})
	d.Message = "`" + sign + "` after `or return` can be read in two ways"
	d.Primary.Text = "between two values, or at the start of what is returned"
	d.Notes = []string{"`or` binds tighter than an operator, so the function would not return `" + value + "` here: `" + sign + "` would go on with the value that the `or` hands on"}
	if p.noLit {
		d.Fixes = []diag.Fix{whole}
		d.Help = []string{"to return a value of its own, use a block, and handle what may be missing before this statement"}
		p.fail(d)
		return true
	}
	block := diag.Fix{Span: source.Span{Start: word.Span.Start, End: end}, Replacement: "{ return " + value + " }", Text: "to return a value of its own, use a block"}
	d.Fixes = []diag.Fix{block, whole}
	if p.peek().Span.Start > op.Span.End {
		d.Fixes = []diag.Fix{whole, block}
	}
	p.fail(d)
	return true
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
// operand of a prefix operator is a unary expression with the `or` that follows it, but
// behind a `<-`, where received is set: the `or` then handles what is received.
func (p *parser) prefixed(what string, received bool) (int32, bool) {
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
			p.noValueAfter(tok)
			return 0, false
		}
		operand, ok := int32(0), false
		if received {
			operand, ok = p.prefixed("an expression", true)
		} else {
			operand, ok = p.unary("an expression")
		}
		if !ok {
			return 0, false
		}
		span := source.Span{Start: tok.Span.Start, End: p.tree.Nodes[operand].Span.End}
		return p.add(Node{Kind: NodeUnary, Op: tok.Kind, Span: span, A: operand}), true
	case Arrow:
		if p.peek().Kind == Chan {
			return p.receiveType()
		}
		p.advance()
		if !p.startsExpression(p.tok()) {
			d := p.expected("a channel", "the channel to receive from goes here")
			d.Related = []diag.Label{{Span: tok.Span, Text: "`<-` receives a value from the channel that follows, as in `<-ch`"}}
			p.fail(d)
			return 0, false
		}
		// The `or` that follows handles what is received, not the channel.
		operand, ok := p.prefixed("a channel", true)
		if !ok {
			return 0, false
		}
		span := source.Span{Start: tok.Span.Start, End: p.tree.Nodes[operand].Span.End}
		return p.add(Node{Kind: NodeUnary, Op: tok.Kind, Span: span, A: operand}), true
	case Go:
		// An `or` that follows would handle the channel, which is always there.
		return p.goCall(NodeGoValue, func() (int32, bool) { return p.prefixed("a call", true) })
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

// receiveType parses what starts with `<-chan` where an expression is expected: the type of a
// channel to receive from, as in `make(<-chan int)` or in a type argument. A conversion to such
// a type has parentheses: `<-chan int(c)` would be a receive in Go.
func (p *parser) receiveType() (int32, bool) {
	start := p.tok().Span.Start
	typ, ok := p.coreType()
	if !ok {
		return 0, false
	}
	open := p.tok()
	if open.Kind == LeftParen {
		written := p.file.Slice(p.tree.Nodes[typ].Span)
		p.fail(diag.Diagnostic{
			Code:    diag.UnexpectedToken,
			Message: "`" + written + "(...)` can be read in two ways",
			Primary: diag.Label{Span: source.Span{Start: start, End: open.Span.End}, Text: "a conversion to `" + written + "`, or a receive from a `" + strings.TrimSpace(strings.TrimPrefix(written, "<-")) + "`"},
			Fixes:   []diag.Fix{{Span: p.tree.Nodes[typ].Span, Replacement: "(" + written + ")", Text: "to convert, put the type in parentheses"}},
			Help:    []string{"a value that has the type `chan T` needs no conversion where a `<-chan T` is expected"},
		})
		return 0, false
	}
	return p.suffixes(typ)
}

// PrimaryExpr = Operand | Conversion | PrimaryExpr Selector | PrimaryExpr Index |
//
//	PrimaryExpr Instance | PrimaryExpr Slice | PrimaryExpr Arguments |
//	PrimaryExpr TypeAssertion .
//
// TypeAssertion = "." "(" PlainType ")" .
//
// Operand     = Literal | OperandName | "(" Expression ")" .
// Literal     = BasicLit | CompositeLit | FunctionLit .
// BasicLit    = int_lit | float_lit | rune_lit | string_lit .
// OperandName = identifier .
// Conversion  = PlainType "(" Expression [ "," ] ")" .
// Selector    = "." identifier .
// Index       = "[" TypeArg "]" .
// Instance    = "[" TypeArg "," { TypeArg "," } [ TypeArg ] "]" .
// Slice       = "[" [ Expression ] ":" [ Expression ] "]" .
//
// A conversion is parsed as a call whose function is a type. The `?` of an optional type
// follows its operand like the other suffixes, as in `int?(n)`.
func (p *parser) primary(what string) (int32, bool) {
	tok := p.tok()
	node := int32(0)
	switch tok.Kind {
	case Ident:
		if p.startsMarkedFunc() {
			typ, ok := p.markedFuncType()
			if !ok {
				return 0, false
			}
			node = typ
			break
		}
		if p.startsSharedArg() {
			typ, ok := p.sharedInExpression()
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
		if p.tok().Kind == Not && p.parens == p.listParens+1 && p.braces == p.listBraces {
			// `F[(int ! error)]`: a result type in parentheses as a type argument.
			failure, ok := p.errorType()
			if !ok {
				return 0, false
			}
			inner = p.add(Node{Kind: NodeResultType, Span: p.span(p.start(inner)), A: inner, B: failure})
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
		typ, ok := p.chanType()
		if !ok {
			return 0, false
		}
		node = typ
	default:
		d := p.expected(what, "this cannot start "+what)
		switch tok.Kind {
		case Range:
			d.Primary.Text = "`range` can only stand in the header of a `for` statement"
			d.Help = []string{"to loop over the elements, write `for i, v := range x { ... }`"}
		case Case, Default:
			d.Primary.Text = "`" + tok.Kind.String() + "` can only stand in the body of a `switch` or a `select` statement"
		case Else:
			d.Primary.Text = "`else` can only follow the `}` that ends the block of an `if`"
		}
		p.fail(d)
		return 0, false
	}
	return p.suffixes(node)
}

// suffixes parses what follows an operand and belongs to it: calls, selectors, indices, the
// elements of a composite literal and the `?` of an optional type.
func (p *parser) suffixes(node int32) (int32, bool) {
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
		case tok.Kind == LeftBrace && p.headerName(node) && p.literalInHeader(node, false):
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
			inList := p.parens == p.listParens && p.braces == p.listBraces
			inParens := p.parens == p.listParens+1 && p.braces == p.listBraces
			if next := p.peek().Kind; passes && (k == NodeIndex || k == NodeInstance) && p.namesType(node) &&
				((inList && (next == RightBracket || next == Comma || next == Not)) || (inParens && next == RightParen) ||
					next == LeftParen || (next == RightParen && p.peekAt(2).Kind == LeftParen)) {
				// `F[G[int]?]`: an optional type as a type argument, or `xs[ys[i]?]`
				// with the `?` of another language. `G[int]?(x)` and `(G[int]?)(x)` are
				// conversions, and `ys[i]?(x)` is none. The checker knows which.
				passes = false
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
					Help: []string{"for an optional that holds " + lead + ", write the " + what + " alone, `" + text[p.start(node):p.tree.Nodes[node].Span.End] + "{...}`: where the optional is expected, it is stored as the value"},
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

// funcWord returns the flag of a word that stands before `func` in a type, FlagMutating or
// FlagOnce, and 0 for every other token.
func (p *parser) funcWord(tok Token) uint32 {
	switch {
	case p.isWord(tok, "mutating"):
		return FlagMutating
	case p.isWord(tok, "once"):
		return FlagOnce
	}
	return 0
}

// startsMarkedFunc reports whether a function type with a word before `func` starts here, or
// one with both words, which markedFunc reports.
func (p *parser) startsMarkedFunc() bool {
	if p.funcWord(p.tok()) == 0 {
		return false
	}
	return p.peek().Kind == Func || p.pos+2 < len(p.toks) && p.funcWord(p.peek()) != 0 && p.toks[p.pos+2].Kind == Func
}

// markedFunc reads the word before `func` and returns its flag. The words are keywords only
// there. The answer is false for two of them, which it reports.
func (p *parser) markedFunc() (uint32, bool) {
	word, flag := p.tok(), p.funcWord(p.tok())
	p.mark(ClassOwnership)
	p.advance()
	second, other := p.tok(), p.funcWord(p.tok())
	if other == 0 {
		return flag, true
	}
	p.mark(ClassOwnership)
	d := diag.Diagnostic{
		Code:    diag.UnexpectedToken,
		Message: "a function type is written with one word before `func`, and this one has two",
		Primary: diag.Label{Span: source.Span{Start: word.Span.Start, End: second.Span.End}, Text: "both `" + p.file.Slice(word.Span) + "` and `" + p.file.Slice(second.Span) + "` stand here"},
	}
	switch {
	case flag == other:
		d.Primary.Text = "`" + p.file.Slice(word.Span) + "` stands here twice"
		d.Fixes = []diag.Fix{{Span: source.Span{Start: word.Span.Start, End: second.Span.Start}, Replacement: "", Text: "remove one of the two"}}
	case flag == FlagMutating:
		d.Notes = []string{"a `once func` is called at most once, so it may change what it captured, and give it away as well: `mutating` has nothing to add"}
		d.Fixes = []diag.Fix{{Span: source.Span{Start: word.Span.Start, End: second.Span.Start}, Replacement: "", Text: "remove `mutating`"}}
	default:
		d.Notes = []string{"a `once func` is called at most once, so it may change what it captured, and give it away as well: `mutating` has nothing to add"}
		d.Fixes = []diag.Fix{{Span: source.Span{Start: word.Span.End, End: second.Span.End}, Replacement: "", Text: "remove `mutating`"}}
	}
	p.fail(d)
	return 0, false
}

// markedFuncType parses `mutating func(...)` and `once func(...)` where an operand is
// expected, as in the conversion `(mutating func() int)(f)`. The word belongs to a type:
// what a function literal does with what it captured is read from its body, so a literal
// with the word is an error.
func (p *parser) markedFuncType() (int32, bool) {
	word := p.tok()
	flag, ok := p.markedFunc()
	if !ok {
		return 0, false
	}
	node, ok := p.funcLit()
	if !ok {
		return 0, false
	}
	if p.tree.Nodes[node].Kind == NodeFuncLit {
		note := "whether a function literal may change what it captured is read from its body: one that assigns a variable of the function around it, or lends one for writing, is a `mutating func`, and every other one is a `func`"
		if flag == FlagOnce {
			note = "the parameter that a function literal is given for says whether it is called at most once: for one declared `once func(...)` the literal may give away what it captured"
		}
		p.fail(diag.Diagnostic{
			Code:    diag.UnexpectedToken,
			Message: "a function literal is not written with `" + p.file.Slice(word.Span) + "`",
			Primary: diag.Label{Span: word.Span, Text: "the word belongs to a function type"},
			Notes:   []string{note},
			Fixes:   []diag.Fix{{Span: source.Span{Start: word.Span.Start, End: p.tree.Nodes[node].Span.Start}, Replacement: "", Text: "remove the word"}},
		})
		return 0, false
	}
	p.tree.Nodes[node].Flag |= flag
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
	if p.tok().Kind == LeftBracket && p.afterBrackets(0).Kind == LeftParen {
		// `func[T any](x T) T { ... }`: a literal is a value, and a function with type
		// parameters is none until it has its type arguments.
		p.fail(diag.Diagnostic{
			Code:    diag.UnexpectedToken,
			Message: "a function literal has no type parameters",
			Primary: diag.Label{Span: p.group(), Text: "expected `(` here"},
			Related: []diag.Label{{Span: keyword.Span, Text: "`func` starts a function literal, which is a value"}},
			Notes:   []string{"a function with type parameters is a function for each list of type arguments, and no value until it is given one; a literal is a value where it is written"},
			Help:    []string{"declare the function with a name at the top level of the file, where it can have type parameters; a literal inside a function with type parameters may use those"},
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
		p.withoutBody(signature)
		return p.add(Node{Kind: NodeFuncType, Span: p.span(start), B: signature}), true
	}
	if p.tree.Nodes[signature].Flag&FlagVariadic != 0 {
		params := p.tree.Nodes[signature].A
		from := p.tree.Nodes[p.tree.ListAt(params, p.tree.ListLen(params)-1)].Span.End
		at := from + strings.Index(p.file.Text[from:], "...")
		p.dotsWithoutType(source.Span{Start: at, End: at + len("...")}, 0)
		return 0, false
	}
	outer := p.noResult
	p.noResult = p.returnsNothing(signature)
	body := p.handlerBlock()
	p.noResult = outer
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

// Index     = "[" TypeArg "]" .
// Slice     = "[" [ Expression ] ":" [ Expression ] "]" .
// Instance  = "[" TypeArg "," { TypeArg "," } [ TypeArg ] "]" .
// TypeArg   = Expression | Type .
//
// With one operand in the brackets the form is an index, and the checker says whether
// it indexes a value or gives a type argument, by what the operand in front is. With a
// comma it is an instance. Each operand is read as an expression, which covers most
// types, and goes on as a type where an expression cannot: at the `!` of a result type,
// and at a `?` (see the postfix loop).
func (p *parser) index(operand int32) (int32, bool) {
	parens, braces := p.listParens, p.listBraces
	node, ok := p.indexed(operand)
	p.listParens, p.listBraces = parens, braces
	return node, ok
}

func (p *parser) indexed(operand int32) (int32, bool) {
	open := p.tok()
	p.advance()
	p.parens++
	p.listParens, p.listBraces = p.parens, p.braces
	outer := p.noLit
	p.noLit = false
	low := int32(0)
	high := int32(0)
	window := false
	ok := true
	if p.tok().Kind != Colon {
		low, ok = p.typeArg()
	}
	if ok && p.tok().Kind == Comma {
		args := []int32{low}
		for ok && p.tok().Kind == Comma {
			p.advance()
			if p.tok().Kind == RightBracket {
				break
			}
			if !p.startsExpression(p.tok()) && !p.startsType(p.tok()) {
				d := p.expected("a type argument", "a type argument goes here")
				d.Related = []diag.Label{{Span: open.Span, Text: "the list starts here"}}
				p.fail(d)
				ok = false
				break
			}
			low, ok = p.typeArg()
			args = append(args, low)
		}
		p.noLit = outer
		if !ok {
			return 0, false
		}
		if p.tok().Kind != RightBracket {
			d := p.expected("`,` or `]`", "the list is still open here")
			d.Related = []diag.Label{{Span: open.Span, Text: "the list starts here"}}
			if p.tok().Kind == Colon {
				d.Notes = []string{"a list in brackets gives type arguments, as in `Pair[string, int]`; a window of a slice has one value on each side of its `:`"}
			}
			p.fail(d)
			p.abandon(open)
			return 0, false
		}
		p.advance()
		p.parens--
		return p.add(Node{Kind: NodeInstance, Span: p.span(p.start(operand)), A: operand, B: p.addList(args)}), true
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

// typeArg parses one operand of the brackets that follow an operand: an expression, or
// a type. An expression reads every type but a result type, whose `!` no expression has
// after an operand; there the operand is the type of the value.
func (p *parser) typeArg() (int32, bool) {
	arg, ok := p.expression("an index")
	if !ok {
		return 0, false
	}
	if p.tok().Kind != Not {
		return arg, true
	}
	failure, ok := p.errorType()
	if !ok {
		return 0, false
	}
	return p.add(Node{Kind: NodeResultType, Span: p.span(p.start(arg)), A: arg, B: failure}), true
}

// literalType reports whether a `{` after this operand opens a composite literal. After
// a type it always does. After a name it does too, and after a name with type arguments,
// except in the header of an `if`, `for` or `switch`, where the `{` opens the
// statement's block.
func (p *parser) literalType(operand int32) bool {
	switch p.tree.Nodes[operand].Kind {
	case NodeArrayType, NodeSliceType, NodeMapType, NodeStructType:
		return true
	}
	return !p.noLit && p.namesType(operand)
}

// namesType reports whether an operand is written as the name of a type is: a name, a
// name of another package (`shapes.Point`), or one of these with type arguments
// (`Pair[string, int]`).
func (p *parser) namesType(operand int32) bool {
	n := p.tree.Nodes[operand]
	switch n.Kind {
	case NodeIdent:
		return true
	case NodeSelector:
		return p.tree.Nodes[n.A].Kind == NodeIdent
	case NodeIndex, NodeInstance:
		k := p.tree.Nodes[n.A].Kind
		return k == NodeIdent || (k == NodeSelector && p.namesType(n.A))
	}
	return false
}

// headerName reports whether an operand in the header of a statement may be the type of
// a composite literal that was meant: a name, or a name with type arguments.
func (p *parser) headerName(operand int32) bool {
	k := p.tree.Nodes[operand].Kind
	return k == NodeIdent || ((k == NodeIndex || k == NodeInstance) && p.namesType(operand))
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
// LiteralType  = TypeName [ TypeArgs ] | ArrayType | SliceType | MapType | StructType .
// LiteralValue = "{" [ ElementList [ "," ] ] "}" .
// ElementList  = KeyedElement { "," KeyedElement } .
// KeyedElement = [ Key ":" ] Element .
// Key          = Expression | LiteralValue .
// Element      = Expression | LiteralValue .
//
// typ is 0 for a value inside another literal, whose type is left out.
// markResults classes the `!` that opens a type argument of the type of a literal as
// the mark of a result, as in `Small[! E]{}`: the brackets were read as an index, where
// `!` is the operator, and in front of a literal they hold types.
func (p *parser) markResults(typ int32) {
	n := p.tree.Node(typ)
	args := []int32{}
	switch n.Kind {
	case NodeIndex:
		args = append(args, n.B)
	case NodeInstance:
		for i := 0; i < p.tree.ListLen(n.B); i++ {
			args = append(args, p.tree.ListAt(n.B, i))
		}
	}
	for _, arg := range args {
		if arg == 0 {
			continue
		}
		if a := p.tree.Node(arg); a.Kind == NodeUnary && a.Op == Not {
			p.tree.Marks = append(p.tree.Marks, Mark{At: a.Span.Start, Class: ClassResult})
		}
	}
}

func (p *parser) literalValue(typ int32) (int32, bool) {
	open := p.tok()
	start := open.Span.Start
	if typ != 0 {
		start = p.start(typ)
		p.markResults(typ)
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
	flag := uint32(0)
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
