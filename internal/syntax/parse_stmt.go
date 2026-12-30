package syntax

import (
	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/source"
)

// Block = "{" StatementList "}" .
func (p *parser) block() int32 {
	open := p.tok()
	p.advance()
	stmts := p.statementList(open, false)
	if p.tok().Kind == RightBrace {
		p.advance()
	}
	return p.add(Node{Kind: NodeBlock, Span: source.Span{Start: open.Span.Start, End: p.previousEnd(open.Span.End)}, A: p.addList(stmts)})
}

// StatementList = { Statement ";" } .
//
// The semicolon after the last statement may be left out. The list ends at the `}` of
// the block that holds it, and inside a `switch` also at the next `case` or `default`.
func (p *parser) statementList(open Token, clauses bool) []int32 {
	stmts := []int32{}
	ofOr := p.ofOr
	p.ofOr = false
	for {
		k := p.tok().Kind
		if k == RightBrace || (clauses && (k == Case || k == Default)) {
			return stmts
		}
		p.quiet = false
		p.lexical = false
		p.parens = 0
		p.braces = 0
		p.noLit = false
		if k == EOF {
			p.unclosedBlock(open)
			return stmts
		}
		if k == Semicolon {
			p.advance()
			continue
		}
		p.valued = ofOr
		stmts = append(stmts, p.statement())
		k = p.tok().Kind
		if k != Semicolon && k != RightBrace && k != EOF && !(clauses && (k == Case || k == Default)) {
			p.fail(p.expected("the end of the statement", "a new statement must start on a new line, or after `;`"))
			p.syncStatement(false)
		}
	}
}

// Statement = Declaration | LabeledStmt | SimpleStmt | ReturnStmt | BreakStmt |
//
//	ContinueStmt | FallthroughStmt | Block | IfStmt | SwitchStmt | SelectStmt | ForStmt |
//	GoStmt | DeferStmt | UnsafeStmt .
//
// FallthroughStmt = "fallthrough" .
func (p *parser) statement() int32 {
	tok := p.tok()
	start := tok.Span.Start
	node := int32(0)
	ok := false
	lineEndOnly := false
	valued := p.valued
	p.valued = false
	switch tok.Kind {
	case LeftBrace:
		return p.block()
	case Const, Var, Type:
		node, ok = p.declaration()
	case If:
		lineEndOnly = true
		node, ok = p.ifStmt()
	case For:
		lineEndOnly = true
		node, ok = p.forStmt()
	case Switch:
		lineEndOnly = true
		node, ok = p.switchStmt()
	case Return:
		node, ok = p.returnStmt()
	case Break, Continue:
		node, ok = p.branchStmt()
	case Fallthrough:
		p.advance()
		node, ok = p.add(Node{Kind: NodeFallthrough, Span: tok.Span}), true
	case Goto:
		lineEndOnly = true
		p.unsupportedWithHelp(tok.Span, "`goto` statements", []string{
			"to leave or repeat an outer loop, label it and use `break` or `continue` with the label",
		})
	case Defer:
		lineEndOnly = true
		node, ok = p.deferStmt()
	case Go:
		lineEndOnly = true
		node, ok = p.goStmt()
	case Select:
		lineEndOnly = true
		node, ok = p.selectStmt()
	case Func:
		lineEndOnly = true
		if p.peek().Kind == Ident {
			name := p.file.Slice(p.peek().Span)
			p.fail(diag.Diagnostic{
				Code:    diag.UnexpectedToken,
				Message: "a function cannot be declared inside another function",
				Primary: diag.Label{Span: source.Span{Start: start, End: p.peek().Span.End}, Text: "this declaration is inside a function body"},
				Help: []string{
					"move the declaration to the top level of the file",
					"or hold a function literal in a variable: `" + name + " := func(...) { ... }`",
				},
			})
		} else {
			// A function literal that is called where it stands.
			p.valued = valued
			expr, kind, fine := p.simple(false)
			if fine {
				node, ok = p.wrap(expr, kind), true
			}
		}
	default:
		if tok.Kind == Ident && p.peek().Kind == Colon {
			return p.labeled()
		}
		if p.startsUnsafeBlock() {
			return p.unsafeStmt()
		}
		p.valued = valued
		expr, kind, fine := p.simple(false)
		if fine {
			node, ok = p.wrap(expr, kind), true
		}
	}
	if !ok {
		p.syncStatement(lineEndOnly)
		return p.bad(start)
	}
	return node
}

// startsUnsafeBlock reports whether the current token starts an `unsafe` block.
// `unsafe` is a keyword there: where a statement starts and a `{` follows, on its line
// or, by mistake, on the next one. Everywhere else it is a name, that of the package
// `unsafe` as a rule.
func (p *parser) startsUnsafeBlock() bool {
	if !p.isWord(p.tok(), "unsafe") {
		return false
	}
	return p.peek().Kind == LeftBrace || lineEnd(p.peek()) && p.peekAt(2).Kind == LeftBrace
}

// UnsafeStmt = "unsafe" Block .
func (p *parser) unsafeStmt() int32 {
	word := p.tok()
	p.mark(ClassContextual)
	p.advance()
	p.openBrace(word.Span.Start, "an `unsafe` block", "`unsafe`", "statement")
	body := p.block()
	span := source.Span{Start: word.Span.Start, End: p.tree.Nodes[body].Span.End}
	return p.add(Node{Kind: NodeUnsafe, Span: span, A: body})
}

// The kinds of simple statement that simple tells apart for its callers.
const (
	simpleExpr  = iota // an expression; the node is the expression itself
	simpleOther        // an assignment, a short declaration, `x++`, `x--` or a send
	simpleRange        // the range clause of a `for` statement: a NodeRange without its body
)

// wrap turns what simple returned into a statement node.
func (p *parser) wrap(node int32, kind int) int32 {
	if kind != simpleExpr {
		return node
	}
	return p.add(Node{Kind: NodeExprStmt, Span: p.tree.Nodes[node].Span, A: node})
}

func isAssignOp(k Kind) bool {
	switch k {
	case Assign, AddAssign, SubAssign, MulAssign, QuoAssign, RemAssign, AndAssign,
		OrAssign, XorAssign, ShlAssign, ShrAssign, AndNotAssign:
		return true
	}
	return false
}

// SimpleStmt     = ExpressionStmt | SendStmt | IncDecStmt | Assignment | ShortVarDecl .
// ExpressionStmt = Expression .
// SendStmt       = Expression "<-" Expression .
// IncDecStmt     = Expression ( "++" | "--" ) .
// Assignment     = ExpressionList assign_op ExpressionList .
// ShortVarDecl   = IdentifierList ":=" ExpressionList .
// RangeClause    = [ ExpressionList "=" | IdentifierList ":=" ] "range" Expression .
//
// A range clause is accepted only where the caller says so: in a `for` header. A list of
// expressions alone is no statement, but as the last one in the block of an `or`: see OrValues.
func (p *parser) simple(rangeOK bool) (int32, int, bool) {
	start := p.tok().Span.Start
	valued := p.valued
	p.valued = false
	left, ok := p.expressionList("a statement")
	if !ok {
		return 0, 0, false
	}
	op := p.tok()
	switch k := op.Kind; {
	case k == Define || isAssignOp(k):
		if k == Define {
			for _, item := range left {
				if p.tree.Nodes[item].Kind != NodeIdent {
					p.fail(diag.Diagnostic{
						Code:    diag.UnexpectedToken,
						Message: "`:=` declares new variables, so only names can stand on its left",
						Primary: diag.Label{Span: p.tree.Nodes[item].Span, Text: "this is not a name"},
						Related: []diag.Label{{Span: op.Span, Text: "declared here"}},
						Help:    []string{"to assign to something that exists already, use `=`"},
					})
					return 0, 0, false
				}
			}
		}
		p.assignAt = op.Span
		p.advance()
		if p.tok().Kind == Range && (k == Define || k == Assign) {
			if !rangeOK {
				d := p.expected("an expression", "`range` can only stand in the header of a `for` statement")
				d.Help = []string{"to loop over the elements, write `for i, v := range x { ... }`"}
				p.fail(d)
				return 0, 0, false
			}
			return p.rangeClause(start, left, k)
		}
		if !p.valueAfter(op) {
			return 0, 0, false
		}
		right, ok := p.expressionList("an expression")
		if !ok {
			return 0, 0, false
		}
		node := p.add(Node{Kind: NodeAssign, Op: k, Span: p.span(start), A: p.addList(left), B: p.addList(right)})
		return node, simpleOther, true
	case k == Inc || k == Dec:
		if len(left) != 1 {
			p.fail(diag.Diagnostic{
				Code:    diag.UnexpectedToken,
				Message: "`" + k.String() + "` changes one value, not a list",
				Primary: diag.Label{Span: op.Span, Text: "this follows a list of " + count(len(left)) + " expressions"},
				Help:    []string{"write one statement for each value"},
			})
			return 0, 0, false
		}
		p.advance()
		return p.add(Node{Kind: NodeIncDec, Op: k, Span: p.span(start), A: left[0]}), simpleOther, true
	case k == Arrow:
		if len(left) != 1 {
			p.fail(diag.Diagnostic{
				Code:    diag.UnexpectedToken,
				Message: "`<-` sends on one channel, not on a list",
				Primary: diag.Label{Span: op.Span, Text: "this follows a list of " + count(len(left)) + " expressions"},
				Help:    []string{"write one statement for each channel"},
			})
			return 0, 0, false
		}
		p.assignAt = op.Span
		p.advance()
		if !p.startsExpression(p.tok()) {
			d := p.expected("a value", "the value to send goes here")
			d.Related = []diag.Label{{Span: op.Span, Text: "`<-` sends the value on its right on the channel on its left, as in `ch <- v`"}}
			p.fail(d)
			return 0, 0, false
		}
		value, ok := p.expression("a value")
		if !ok {
			return 0, 0, false
		}
		if next := p.tok(); next.Kind == Comma {
			p.fail(diag.Diagnostic{
				Code:    diag.UnexpectedToken,
				Message: "a send gives one value",
				Primary: diag.Label{Span: next.Span, Text: "expected the end of the statement here"},
				Help:    []string{"send the values one after the other, or a struct that holds them"},
			})
			return 0, 0, false
		}
		return p.add(Node{Kind: NodeSend, Span: p.span(start), A: left[0], B: value}), simpleOther, true
	}
	if len(left) > 1 {
		if next := p.tok().Kind; valued && (next == RightBrace || next == Semicolon && p.peek().Kind == RightBrace) {
			// OrValues = Expression "," ExpressionList .
			return p.add(Node{Kind: NodeValues, Span: p.span(start), A: p.addList(left)}), simpleOther, true
		}
		d := p.expected("`=` or `:=`", "a list of expressions must be assigned to, or declared")
		d.Related = []diag.Label{{
			Span: source.Span{Start: start, End: p.previousEnd(start)},
			Text: "this is a list of " + count(len(left)) + " expressions",
		}}
		if valued {
			d.Help = []string{"the values that the block of an `or` gives are its last statement"}
		}
		p.fail(d)
		return 0, 0, false
	}
	return left[0], simpleExpr, true
}

// count writes a small number in words, for messages.
func count(n int) string {
	words := []string{"no", "one", "two", "three", "four", "five", "six", "seven", "eight", "nine"}
	if n >= 0 && n < len(words) {
		return words[n]
	}
	return "many"
}

// rangeClause parses from `range` on. The loop's body is added by forStmt. With `&`
// before what it ranges over, the loop borrows each element in place.
func (p *parser) rangeClause(start int, variables []int32, op Kind) (int32, int, bool) {
	keyword := p.tok()
	p.advance()
	if !p.startsExpression(p.tok()) {
		d := p.expected("an expression", "what the loop ranges over goes here")
		d.Related = []diag.Label{{Span: keyword.Span, Text: "`range` needs a value on its right"}}
		p.fail(d)
		return 0, 0, false
	}
	over, ok := p.expression("an expression")
	if !ok {
		return 0, 0, false
	}
	node := p.add(Node{Kind: NodeRange, Op: op, Span: p.span(start), A: p.addList(variables), B: over})
	return node, simpleRange, true
}

// DeferStmt = "defer" Expression .
//
// The expression must be a call. Its function and its arguments are computed where the
// statement stands, and the call runs when the function around it returns.
func (p *parser) deferStmt() (int32, bool) {
	return p.callAfter(NodeDefer, func() (int32, bool) { return p.expression("a call") }, laterCall{
		missing: "the call to run when the function returns goes here",
		follows: "`defer` is followed by a call, as in `defer f.Close()`",
		does:    "`defer` runs a call when the function around it returns",
		handles: "to handle what a deferred call returns, defer a function literal: `defer func() { ... }()`",
	})
}

// GoStmt = "go" Expression .
//
// The expression must be a call. Its function and its arguments are computed where the
// statement stands, and the call runs in a goroutine of its own.
func (p *parser) goStmt() (int32, bool) {
	return p.goCall(NodeGo, func() (int32, bool) { return p.expression("a call") })
}

// goCall parses what starts with `go`, a statement or an expression: `r := go load(url)` gives the
// channel on which the result of the call comes. operand parses what follows the word.
func (p *parser) goCall(kind NodeKind, operand func() (int32, bool)) (int32, bool) {
	return p.callAfter(kind, operand, laterCall{
		missing: "the call that the goroutine makes goes here",
		follows: "`go` is followed by a call, as in `go serve(conn)`",
		does:    "`go` starts a goroutine, which makes one call",
		handles: "to handle what the call returns, start a function literal that does: `go func() { ... }()`",
	})
}

// laterCall says, for a message on `defer` or `go`, what stands after the word and what the word
// does.
type laterCall struct {
	missing string // the label where nothing follows
	follows string // an example of the statement
	does    string // what the statement is for
	handles string // the help for a call with an `or`
}

// callAfter parses a keyword and a call which does not run where it is written. operand parses
// what follows the keyword.
func (p *parser) callAfter(kind NodeKind, operand func() (int32, bool), says laterCall) (int32, bool) {
	keyword := p.tok()
	word := "`" + keyword.Kind.String() + "`"
	p.advance()
	if !p.startsExpression(p.tok()) {
		d := p.expected("a call", says.missing)
		d.Related = []diag.Label{{Span: keyword.Span, Text: says.follows}}
		p.fail(d)
		return 0, false
	}
	call, ok := operand()
	if !ok {
		return 0, false
	}
	n := p.tree.Nodes[call]
	sends := kind != NodeGoValue && p.tok().Kind == Arrow
	if n.Kind != NodeCall || sends {
		d := diag.Diagnostic{
			Code:    diag.UnexpectedToken,
			Message: word + " needs a call",
			Primary: diag.Label{Span: n.Span, Text: "this is not a call"},
			Related: []diag.Label{{Span: keyword.Span, Text: says.does}},
		}
		if sends {
			// `defer ch <- v`: a send is a statement, and stands in the body of a function.
			p.advance()
			if value, ok := p.expression("the value to send"); ok {
				n.Span.End = p.tree.Nodes[value].Span.End
				d.Primary = diag.Label{Span: n.Span, Text: "this is a send, which is a statement and no call"}
				d.Fixes = []diag.Fix{{Span: n.Span, Replacement: "func() { " + p.file.Slice(n.Span) + " }()", Text: "write a function literal that sends, and call it"}}
				p.failParsed(d)
			}
			return 0, false
		}
		inner := n
		for inner.Kind == NodeParen {
			inner = p.tree.Nodes[inner.A]
		}
		switch {
		case kind == NodeGoValue && n.Kind == NodeSelector && p.tree.Nodes[n.A].Kind == NodeCall:
			call, name := p.file.Slice(p.tree.Nodes[n.A].Span), p.file.Slice(p.tree.Nodes[n.B].Span)
			d.Primary.Text = "this is a part of what the call returns, or a method that is not called"
			d.Help = []string{
				"for a part of the result, start the call and receive its result first: `r := go " + call + "`, and later `(<-r or { ... })." + name + "`",
				"to call a method on the result, write `go " + call + "." + name + "()`",
			}
		case n.Kind == NodeIdent || n.Kind == NodeSelector:
			d.Fixes = []diag.Fix{{Span: source.Span{Start: n.Span.End, End: n.Span.End}, Replacement: "()", Text: "call it"}}
		case n.Kind == NodeFuncLit:
			d.Primary.Text = "this function literal is never called"
			d.Fixes = []diag.Fix{{Span: source.Span{Start: n.Span.End, End: n.Span.End}, Replacement: "()", Text: "call the literal"}}
		case n.Kind == NodeUnary && n.Op == Arrow:
			d.Primary.Text = "this receives a value, and is no call"
			if kind != NodeGoValue {
				d.Fixes = []diag.Fix{{Span: n.Span, Replacement: "func() { " + p.file.Slice(n.Span) + " }()", Text: "write a function literal that receives, and call it"}}
			}
		case n.Kind == NodeParen && p.tree.Nodes[n.A].Kind == NodeCall:
			d.Primary.Text = "the call stands in parentheses"
			d.Fixes = []diag.Fix{{Span: n.Span, Replacement: p.file.Slice(p.tree.Nodes[n.A].Span), Text: "remove the parentheses"}}
		case n.Kind == NodeOr:
			d.Primary.Text = "this is a call with an `or`, which yields a value"
			d.Help = []string{says.handles}
		case inner.Kind == NodeGoValue:
			n = inner
			d.Primary.Text = "this starts a goroutine, and is no call"
			if kind == NodeDefer {
				d.Help = []string{"to start the goroutine when the function returns, defer a function literal: `defer func() { " + p.file.Slice(n.Span) + " }()`"}
			} else {
				d.Fixes = []diag.Fix{{Span: source.Span{Start: keyword.Span.Start, End: n.Span.Start}, Replacement: "", Text: "write `go` once"}}
			}
		}
		p.failParsed(d)
		return 0, false
	}
	return p.add(Node{Kind: kind, Span: p.span(keyword.Span.Start), A: call}), true
}

// guard reports whether an expression is the guard of a type switch: `x.(type)`, or
// `&x.(type)` for a switch that borrows what the value holds.
func (p *parser) guard(node int32) bool {
	n := p.tree.Nodes[node]
	if n.Kind == NodeUnary && n.Op == And {
		n = p.tree.Nodes[n.A]
	}
	return n.Kind == NodeTypeAssert && n.B == 0
}

// header parses what stands between `if` or `switch` and the `{`: a simple statement
// followed by `;`, then an expression. Either part may be missing; the caller decides
// whether that is allowed. The results are the statement and the expression.
//
// In place of the expression there may be a short declaration: the presence test
// `if v := opt` and the guard `switch v := x.(type)`. It is returned as it is, a
// NodeAssign, and the caller says whether it fits.
func (p *parser) header() (int32, int32, bool) {
	if p.tok().Kind == LeftBrace {
		return 0, 0, true
	}
	if p.varInHeader() {
		return 0, 0, false
	}
	init := int32(0)
	if !written(p.tok()) {
		expr, kind, ok := p.simple(false)
		if !ok {
			return 0, 0, false
		}
		if !written(p.tok()) {
			return p.tested(0, expr, kind)
		}
		init = p.wrap(expr, kind)
	}
	p.advance()
	if p.tok().Kind == LeftBrace {
		return init, 0, true
	}
	if p.varInHeader() {
		return 0, 0, false
	}
	expr, kind, ok := p.simple(false)
	if !ok {
		return 0, 0, false
	}
	return p.tested(init, expr, kind)
}

// varInHeader reports a `var` declaration in the header of an `if` or a `switch`,
// where only the short form is allowed.
func (p *parser) varInHeader() bool {
	tok := p.tok()
	if tok.Kind != Var {
		return false
	}
	d := diag.Diagnostic{
		Code:    diag.UnexpectedToken,
		Message: "a `var` declaration cannot stand in the header of a statement",
		Primary: diag.Label{Span: tok.Span, Text: "a header declares its variables with `:=`"},
	}
	if p.peek().Kind == Ident && p.peekAt(2).Kind == Assign {
		name := p.file.Slice(p.peek().Span)
		d.Fixes = []diag.Fix{{
			Span:        source.Span{Start: tok.Span.Start, End: p.peekAt(2).Span.End},
			Replacement: name + " :=",
			Text:        "use the short form",
		}}
	} else {
		d.Help = []string{"use the short form, as in `if v := f() { ... }`, or declare the variable before the statement"}
	}
	p.fail(d)
	return true
}

// tested checks the last part of a header: an expression, or a short declaration.
func (p *parser) tested(init int32, expr int32, kind int) (int32, int32, bool) {
	if kind == simpleExpr {
		return init, expr, true
	}
	n := p.tree.Nodes[expr]
	last := int32(0)
	if n.Kind == NodeAssign && p.tree.ListLen(n.B) > 0 {
		last = p.tree.ListAt(n.B, p.tree.ListLen(n.B)-1)
	}
	switch {
	case n.Kind == NodeSend && p.tok().Kind == LeftBrace:
		d := diag.Diagnostic{
			Code:    diag.UnexpectedToken,
			Message: "expected a condition, found a send",
			Primary: diag.Label{Span: p.assignAt, Text: "`<-` sends the value on its right on a channel"},
			Help:    []string{"to test what a channel gives, receive from it: `if v := <-ch { ... }`"},
		}
		p.comparesBelow(&d, p.assignAt)
		p.fail(d)
	case p.tok().Kind == LeftBrace && last != 0 && (p.tree.Nodes[last].Kind == NodeIdent || p.tree.Nodes[last].Kind == NodeInstance) && p.literalInHeader(last, true):
	case n.Kind == NodeAssign && n.Op == Define && p.tok().Kind == LeftBrace:
		return init, expr, true
	case n.Kind == NodeAssign && n.Op == Assign && p.tok().Kind == LeftBrace && last != 0 && p.guard(last):
		p.fail(diag.Diagnostic{
			Code:    diag.UnexpectedToken,
			Message: "a type switch declares its variable with `:=`",
			Primary: diag.Label{Span: p.assignAt, Text: "`=` assigns to a variable that exists; the variable of a type switch is new in each case"},
			Fixes:   []diag.Fix{{Span: p.assignAt, Replacement: ":=", Text: "write `:=`"}},
		})
	case n.Kind == NodeAssign && n.Op == Assign && p.tok().Kind == LeftBrace:
		p.fail(diag.Diagnostic{
			Code:    diag.UnexpectedToken,
			Message: "expected a condition, found an assignment",
			Primary: diag.Label{Span: p.assignAt, Text: "`=` assigns a value; it does not compare"},
			Fixes:   []diag.Fix{{Span: p.assignAt, Replacement: "==", Text: "compare with `==`"}},
		})
	default:
		d := p.expected("`;`", "a statement in this place is followed by `;` and the value to test")
		d.Related = []diag.Label{{Span: n.Span, Text: "this is a statement, not a value"}}
		d.Help = []string{"the full form is `if x := f(); x > 0 { ... }`"}
		p.fail(d)
	}
	return 0, 0, false
}

// IfStmt = "if" [ SimpleStmt ";" ] ( Expression | ShortVarDecl ) Block
//
//	[ "else" ( IfStmt | Block ) ] .
//
// With a short declaration in place of the condition the statement tests an optional
// or a result for presence: the first block runs with the value, the second without.
func (p *parser) ifStmt() (int32, bool) {
	keyword := p.tok()
	start := keyword.Span.Start
	p.advance()
	outer := p.noLit
	p.noLit = true
	init, condition, ok := p.header()
	p.noLit = outer
	if !ok {
		return 0, false
	}
	if condition == 0 {
		p.fail(diag.Diagnostic{
			Code:    diag.UnexpectedToken,
			Message: "this `if` has no condition",
			Primary: diag.Label{Span: p.tok().Span, Text: "expected a condition before this `{`"},
			Related: []diag.Label{{Span: keyword.Span, Text: "an `if` runs its block when the condition after it is true"}},
		})
		return 0, false
	}
	if !p.openBrace(start, "an `if` statement", "its condition", "statement") {
		d := p.expected("`{`", "the block of the `if` must start here")
		d.Help = []string{"the statements an `if` runs always stand between braces: `if x > 0 { ... }`"}
		p.fail(d)
		return 0, false
	}
	then := p.block()
	otherwise := int32(0)
	switch tok := p.tok(); {
	case tok.Kind == Else:
		p.advance()
		switch p.tok().Kind {
		case If:
			otherwise, ok = p.ifStmt()
			if !ok {
				return 0, false
			}
		case LeftBrace:
			otherwise = p.block()
		default:
			d := p.expected("`{` or `if`", "`else` is followed by a block or by another `if`")
			d.Related = []diag.Label{{Span: tok.Span, Text: "after this `else`"}}
			p.fail(d)
			return 0, false
		}
	case lineEnd(tok) && p.peek().Kind == Else:
		other := p.peek()
		d := diag.Diagnostic{
			Code:    diag.UnexpectedToken,
			Message: "`else` must be on the same line as the `}` before it",
			Primary: diag.Label{Span: other.Span, Text: "this `else` starts a new line"},
			Related: []diag.Label{{Span: tok.Span, Text: "a line break here ends the `if` statement"}},
		}
		if p.blank(tok.Span.Start, other.Span.Start) {
			d.Fixes = []diag.Fix{{
				Span:        source.Span{Start: tok.Span.Start, End: other.Span.Start},
				Replacement: " ",
				Text:        "move the `else` up",
			}}
		}
		p.fail(d)
		p.advance()
		p.advance()
		switch p.tok().Kind {
		case If:
			otherwise, ok = p.ifStmt()
			if !ok {
				return 0, false
			}
		case LeftBrace:
			otherwise = p.block()
		default:
			return 0, false
		}
	}
	return p.add(Node{Kind: NodeIf, Span: p.span(start), A: init, B: condition, C: then, D: otherwise}), true
}

// ForStmt   = "for" [ Condition | ShortVarDecl | ForClause | RangeClause ] Block .
// Condition = Expression .
// ForClause = [ SimpleStmt ] ";" [ Condition ] ";" [ SimpleStmt ] .
//
// With a short declaration as its whole header the loop runs while an optional holds a
// value: the declaration is made anew before each turn.
func (p *parser) forStmt() (int32, bool) {
	keyword := p.tok()
	start := keyword.Span.Start
	p.advance()
	outer := p.noLit
	p.noLit = true
	node, ok := p.forHeader(start)
	p.noLit = outer
	if !ok {
		return 0, false
	}
	if !p.openBrace(start, "a `for` statement", "its header", "statement") {
		d := p.expected("`{`", "the body of the loop must start here")
		d.Help = []string{"the statements a loop repeats always stand between braces: `for i < n { ... }`"}
		p.fail(d)
		return 0, false
	}
	body := p.block()
	if p.tree.Nodes[node].Kind == NodeRange {
		p.tree.Nodes[node].C = body
		// The loop as a call, for a loop over a function (see NodeRange).
		over := p.tree.Nodes[node].B
		lit := p.add(Node{Kind: NodeFuncLit, Flag: FlagLoop, Span: p.tree.Nodes[body].Span, C: body})
		p.tree.Nodes[node].D = p.add(Node{Kind: NodeCall, Span: p.tree.Nodes[over].Span, A: over, B: p.addList([]int32{lit})})
	} else if p.tree.Nodes[node].Flag&FlagLoop != 0 {
		// `for v := x { ... }` is the loop `for { if v := x { ... } else { break } }`.
		decl := p.tree.Nodes[node].B
		at := p.tree.Nodes[decl].Span
		leave := p.add(Node{Kind: NodeBreak, Span: at})
		absent := p.add(Node{Kind: NodeBlock, Span: at, A: p.addList([]int32{leave})})
		test := p.add(Node{Kind: NodeIf, Flag: FlagLoop, Span: source.Span{Start: at.Start, End: p.tree.Nodes[body].Span.End}, B: decl, C: body, D: absent})
		p.tree.Nodes[node].B = 0
		p.tree.Nodes[node].D = test
	} else {
		p.tree.Nodes[node].D = body
	}
	p.tree.Nodes[node].Span = p.span(start)
	return node, true
}

// whilePresent reports whether the first part of a `for` header is the whole header of
// a loop that runs while an optional holds a value: a short declaration that the block
// of the loop follows. The second result is false when the `{` was meant to open a
// composite literal, which has been reported.
func (p *parser) whilePresent(expr int32, kind int) (bool, bool) {
	n := p.tree.Nodes[expr]
	if kind == simpleExpr || n.Kind != NodeAssign || n.Op != Define || p.tok().Kind != LeftBrace {
		return false, true
	}
	if p.tree.ListLen(n.B) > 0 {
		last := p.tree.ListAt(n.B, p.tree.ListLen(n.B)-1)
		if k := p.tree.Nodes[last].Kind; (k == NodeIdent || k == NodeInstance) && p.literalInHeader(last, true) {
			return true, false
		}
	}
	return true, true
}

// forHeader parses what stands between `for` and the `{`, and returns a NodeFor or a
// NodeRange that has no body yet.
func (p *parser) forHeader(start int) (int32, bool) {
	if p.tok().Kind == LeftBrace {
		return p.add(Node{Kind: NodeFor, Span: p.span(start)}), true
	}
	if p.tok().Kind == Range {
		node, _, ok := p.rangeClause(start, []int32{}, EOF)
		return node, ok
	}
	full := "the full form is `for i := 0; i < n; i++ { ... }`"
	init := int32(0)
	if !written(p.tok()) {
		expr, kind, ok := p.simple(true)
		if !ok {
			return 0, false
		}
		if kind == simpleRange {
			return expr, true
		}
		if !written(p.tok()) {
			if is, ok := p.whilePresent(expr, kind); is {
				return p.add(Node{Kind: NodeFor, Flag: FlagLoop, Span: p.span(start), B: expr}), ok
			}
			if kind != simpleExpr {
				d := p.expected("`;`", "a loop that starts with a statement goes on with `;` and its condition")
				d.Related = []diag.Label{{Span: p.tree.Nodes[expr].Span, Text: "this is a statement, not a condition"}}
				d.Help = []string{full}
				if n := p.tree.Nodes[expr]; n.Kind == NodeAssign && n.Op == Assign && p.tok().Kind == LeftBrace && p.tree.ListLen(n.A) == 1 && p.tree.ListLen(n.B) == 1 {
					d.Help = append(d.Help, "a loop that runs while an optional holds a value declares its variable with `:=`, as in `for v := next() { ... }`")
				} else if n.Kind == NodeSend && p.tok().Kind == LeftBrace {
					p.comparesBelow(&d, p.assignAt)
				}
				p.fail(d)
				return 0, false
			}
			return p.add(Node{Kind: NodeFor, Span: p.span(start), B: expr}), true
		}
		init = p.wrap(expr, kind)
	}
	p.advance()
	condition := int32(0)
	if p.tok().Kind != Semicolon {
		c, ok := p.expression("a condition")
		if !ok {
			return 0, false
		}
		condition = c
	}
	if !written(p.tok()) {
		d := p.expected("`;`", "the condition of a loop with three parts is followed by `;`")
		if p.tok().Kind == LeftBrace {
			after := p.previousEnd(0)
			d.Fixes = []diag.Fix{{Span: source.Span{Start: after, End: after}, Replacement: ";", Text: "add the `;`"}}
		} else {
			d.Help = []string{full}
		}
		p.fail(d)
		return 0, false
	}
	p.advance()
	post := int32(0)
	if p.tok().Kind != LeftBrace {
		expr, kind, ok := p.simple(false)
		if !ok {
			return 0, false
		}
		if n := p.tree.Nodes[expr]; n.Kind == NodeAssign && n.Op == Define {
			p.tree.Broken = true
			if !p.quiet {
				p.quiet = true
				p.diags = append(p.diags, diag.Diagnostic{
					Code:    diag.UnexpectedToken,
					Message: "the last part of a `for` header cannot declare a variable",
					Primary: diag.Label{Span: p.assignAt, Text: "`:=` declares a new variable each time around"},
					Fixes:   []diag.Fix{{Span: p.assignAt, Replacement: "=", Text: "assign with `=`"}},
				})
			}
			return 0, false
		}
		post = p.wrap(expr, kind)
	}
	return p.add(Node{Kind: NodeFor, Span: p.span(start), A: init, B: condition, C: post}), true
}

// SwitchStmt      = ExprSwitchStmt | TypeSwitchStmt .
// ExprSwitchStmt  = "switch" [ SimpleStmt ";" ] [ Expression ] "{" { CaseClause } "}" .
// CaseClause      = SwitchCase ":" StatementList .
// SwitchCase      = "case" ExpressionList | "default" .
// TypeSwitchStmt  = "switch" [ SimpleStmt ";" ] TypeSwitchGuard "{" { TypeCaseClause } "}" .
// TypeSwitchGuard = [ identifier ":=" ] [ "&" ] PrimaryExpr "." "(" "type" ")" .
// TypeCaseClause  = TypeSwitchCase ":" StatementList .
// TypeSwitchCase  = "case" TypeList | "default" .
// TypeList        = PlainType { "," PlainType } .
func (p *parser) switchStmt() (int32, bool) {
	keyword := p.tok()
	start := keyword.Span.Start
	p.advance()
	outer := p.noLit
	p.noLit = true
	init, tag, ok := p.header()
	p.noLit = outer
	if !ok {
		return 0, false
	}
	types := false
	if tag != 0 {
		n := p.tree.Nodes[tag]
		guard := tag
		if n.Kind == NodeAssign {
			guard = 0
			if p.tree.ListLen(n.A) == 1 && p.tree.ListLen(n.B) == 1 {
				guard = p.tree.ListAt(n.B, 0)
			}
		}
		types = guard != 0 && p.guard(guard)
		if n.Kind == NodeAssign && !types && p.tree.ListLen(n.A) > 1 && p.tree.ListLen(n.B) == 1 {
			right := p.tree.Nodes[p.tree.ListAt(n.B, 0)]
			if p.guard(p.tree.ListAt(n.B, 0)) {
				first := p.tree.Nodes[p.tree.ListAt(n.A, 0)].Span
				last := p.tree.Nodes[p.tree.ListAt(n.A, p.tree.ListLen(n.A)-1)].Span
				p.fail(diag.Diagnostic{
					Code:    diag.UnexpectedToken,
					Message: "a type switch declares one variable",
					Primary: diag.Label{Span: source.Span{Start: first.Start, End: last.End}, Text: "one name goes here"},
					Notes:   []string{"in each case the variable is the value, with the type that the case names; there is no second value to receive"},
					Help:    []string{"write `switch " + p.file.Slice(first) + " := " + p.file.Slice(right.Span) + " { ... }`"},
				})
				return 0, false
			}
		}
		if n.Kind == NodeAssign && !types {
			p.fail(diag.Diagnostic{
				Code:    diag.UnexpectedToken,
				Message: "a `switch` cannot test a declaration",
				Primary: diag.Label{Span: n.Span, Text: "this declares a variable; it is not a value to compare"},
				Help: []string{
					"to declare a variable for the switch, end the declaration with `;` and name the value after it: `switch x := f(); x { ... }`",
					"to switch on the type a value holds, write `switch v := x.(type) { ... }`",
				},
			})
			return 0, false
		}
	}
	if !p.openBrace(start, "a `switch` statement", "its header", "statement") {
		p.fail(p.expected("`{`", "the cases of the `switch` must start here"))
		return 0, false
	}
	open := p.tok()
	p.advance()
	cases := []int32{}
	for p.tok().Kind != RightBrace {
		p.quiet = false
		p.lexical = false
		p.parens = 0
		p.braces = 0
		p.noLit = false
		tok := p.tok()
		if tok.Kind == EOF {
			p.unclosedBlock(open)
			break
		}
		if tok.Kind == Semicolon {
			p.advance()
			continue
		}
		if tok.Kind != Case && tok.Kind != Default {
			d := p.expected("`case` or `default`", "a statement of a `switch` must belong to a case")
			d.Related = []diag.Label{{Span: keyword.Span, Text: "the body of this `switch` starts without one"}}
			p.fail(d)
			p.syncStatement(false)
			continue
		}
		p.advance()
		flag := uint32(0)
		values := []int32{}
		good := true
		switch {
		case tok.Kind == Default:
			flag = FlagDefault
		case p.tok().Kind == Colon && types:
			d := p.expected("a type", "the types this case matches go here")
			d.Related = []diag.Label{{Span: tok.Span, Text: "a `case` of a type switch names at least one type"}}
			d.Help = []string{"for the statements to run when no case matches, write `default:`"}
			p.fail(d)
			good = false
		case p.tok().Kind == Colon:
			d := p.expected("a value", "the values this case matches go here")
			d.Related = []diag.Label{{Span: tok.Span, Text: "a `case` names at least one value"}}
			d.Help = []string{"for the statements to run when no case matches, write `default:`"}
			p.fail(d)
			good = false
		case types:
			values, good = p.typeList()
		default:
			values, good = p.expressionList("a value")
		}
		p.caseColon(tok, good, "the values of a case end with `:`")
		body := p.statementList(open, true)
		cases = append(cases, p.add(Node{Kind: NodeCase, Flag: flag, Span: p.span(tok.Span.Start), A: p.addList(values), B: p.addList(body)}))
	}
	if p.tok().Kind == RightBrace {
		p.advance()
	}
	if types {
		return p.add(Node{Kind: NodeTypeSwitch, Span: p.span(start), A: init, B: tag, C: p.addList(cases)}), true
	}
	return p.add(Node{Kind: NodeSwitch, Span: p.span(start), A: init, B: tag, C: p.addList(cases)}), true
}

// caseColon parses the `:` that ends the header of a case, whose first token is given. good
// says whether what stands before it was parsed, and label what the `:` ends.
func (p *parser) caseColon(first Token, good bool, label string) {
	switch {
	case !good:
		p.syncCase()
	case p.tok().Kind == Colon:
		p.advance()
	default:
		if first.Kind == Default {
			label = "`default` is followed by `:`"
		}
		d := p.expected("`:`", label)
		after := p.previousEnd(0)
		if lineEnd(p.tok()) || p.file.LineOf(p.tok().Span.Start) != p.file.LineOf(after) {
			// Only the `:` is missing: the statements of the case follow as they are.
			d.Primary = diag.Label{Span: source.Span{Start: after, End: after}, Text: label}
			d.Fixes = []diag.Fix{{Span: source.Span{Start: after, End: after}, Replacement: ":", Text: "add the `:`"}}
			p.fail(d)
		} else {
			p.fail(d)
			p.syncCase()
		}
	}
}

// SelectStmt = "select" "{" { CommClause } "}" .
// CommClause = CommCase ":" StatementList .
// CommCase   = "case" ( SendStmt | RecvStmt ) | "default" .
// RecvStmt   = [ ExpressionList "=" | IdentifierList ":=" ] Expression .
//
// The expression of a receive is `<-ch`, with an `or` behind it or without. What else stands
// there is told by the checker, which knows what is a channel.
func (p *parser) selectStmt() (int32, bool) {
	keyword := p.tok()
	start := keyword.Span.Start
	p.advance()
	if !p.openBrace(start, "a `select` statement", "`select`", "statement") {
		if p.startsExpression(p.tok()) {
			p.fail(diag.Diagnostic{
				Code:    diag.UnexpectedToken,
				Message: "a `select` has no value to choose by",
				Primary: diag.Label{Span: p.tok().Span, Text: "expected `{` here"},
				Notes:   []string{"a `select` waits until one of its cases can send or receive, and runs that one"},
				Help:    []string{"name the channels in the cases: `select { case v := <-ch: ... }`", "to choose by a value, write `switch`"},
			})
			return 0, false
		}
		p.fail(p.expected("`{`", "the cases of the `select` must start here"))
		return 0, false
	}
	open := p.tok()
	p.advance()
	cases := []int32{}
	for p.tok().Kind != RightBrace {
		p.quiet = false
		p.lexical = false
		p.parens = 0
		p.braces = 0
		p.noLit = false
		tok := p.tok()
		if tok.Kind == EOF {
			p.unclosedBlock(open)
			break
		}
		if tok.Kind == Semicolon {
			p.advance()
			continue
		}
		if tok.Kind != Case && tok.Kind != Default {
			d := p.expected("`case` or `default`", "a statement of a `select` must belong to a case")
			d.Related = []diag.Label{{Span: keyword.Span, Text: "the body of this `select` starts without one"}}
			p.fail(d)
			p.syncStatement(false)
			continue
		}
		p.advance()
		flag := uint32(0)
		operation := int32(0)
		good := true
		switch {
		case tok.Kind == Default:
			flag = FlagDefault
		case p.tok().Kind == Colon:
			d := p.expected("a send or a receive", "what this case waits for goes here")
			d.Related = []diag.Label{{Span: tok.Span, Text: "a `case` of a `select` sends, as in `case ch <- v:`, or receives, as in `case v := <-ch:`"}}
			d.Help = []string{"for the statements to run when no case can go on at once, write `default:`"}
			p.fail(d)
			good = false
		default:
			expr, kind, ok := p.simple(false)
			good = ok
			if ok {
				operation = p.wrap(expr, kind)
			}
		}
		p.caseColon(tok, good, "the operation of a case ends with `:`")
		body := p.statementList(open, true)
		cases = append(cases, p.add(Node{Kind: NodeCommCase, Flag: flag, Span: p.span(tok.Span.Start), A: operation, B: p.addList(body)}))
	}
	if p.tok().Kind == RightBrace {
		p.advance()
	}
	return p.add(Node{Kind: NodeSelect, Span: p.span(start), A: p.addList(cases)}), true
}

// typeList parses the types of one case of a type switch.
func (p *parser) typeList() ([]int32, bool) {
	list := []int32{}
	for {
		if !p.startsType(p.tok()) {
			d := p.expected("a type", "a case of a type switch names the types it matches")
			if k := p.tok().Kind; k == Int || k == Float || k == String || k == Rune {
				d.Help = []string{"this switch is on the type of a value, so its cases are types such as `int` or `Circle`, not values"}
			}
			p.fail(d)
			return list, false
		}
		typ, ok := p.plainType()
		if !ok {
			return list, false
		}
		list = append(list, typ)
		if p.tok().Kind != Comma {
			return list, true
		}
		p.advance()
	}
}

// syncCase skips the rest of a case header that could not be parsed: through its `:`
// when the line has one, and otherwise to the end of the line.
func (p *parser) syncCase() {
	p.parens = 0
	p.braces = 0
	depth := 0
	for {
		tok := p.tok()
		switch tok.Kind {
		case EOF:
			return
		case LeftParen, LeftBracket, LeftBrace:
			depth++
		case RightParen, RightBracket:
			if depth > 0 {
				depth--
			}
		case RightBrace:
			if depth == 0 {
				return
			}
			depth--
		case Colon:
			if depth == 0 {
				p.advance()
				return
			}
		case Semicolon:
			if depth == 0 {
				return
			}
		}
		p.advance()
	}
}

// LabeledStmt = identifier ":" [ Statement ] .
func (p *parser) labeled() int32 {
	start := p.tok().Span.Start
	label := p.ident()
	p.advance()
	stmt := int32(0)
	if k := p.tok().Kind; k != RightBrace && k != Semicolon && k != EOF && k != Case && k != Default {
		stmt = p.statement()
	}
	return p.add(Node{Kind: NodeLabeled, Span: p.span(start), A: label, B: stmt})
}

// ReturnStmt = "return" [ ExpressionList ] .
func (p *parser) returnStmt() (int32, bool) {
	keyword := p.tok()
	p.advance()
	values := []int32{}
	if k := p.tok().Kind; k != Semicolon && k != RightBrace && k != EOF && k != Case && k != Default {
		list, ok := p.expressionList("a value to return")
		if !ok {
			return 0, false
		}
		values = list
	}
	return p.add(Node{Kind: NodeReturn, Span: p.span(keyword.Span.Start), A: p.addList(values)}), true
}

// BreakStmt    = "break" [ identifier ] .
// ContinueStmt = "continue" [ identifier ] .
func (p *parser) branchStmt() (int32, bool) {
	keyword := p.tok()
	p.advance()
	kind := NodeBreak
	if keyword.Kind == Continue {
		kind = NodeContinue
	}
	label := int32(0)
	if p.tok().Kind == Ident {
		label = p.ident()
	}
	return p.add(Node{Kind: kind, Span: p.span(keyword.Span.Start), A: label}), true
}
