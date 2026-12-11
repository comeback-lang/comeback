package syntax

import (
	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/intern"
	"github.com/comeback-lang/comeback/internal/source"
)

// The parser implements the productions of doc/spec/grammar.ebnf. Anything else that is
// valid comeback is reported as not implemented yet (E0199) and never as a syntax error.
//
// One mistake gets one message. After reporting, the parser stays quiet until it has
// skipped to the next statement or declaration, and it says nothing about a construct
// that holds a token the lexer already reported.
type parser struct {
	file     source.File
	toks     []Token
	pos      int
	tree     Tree
	diags    []diag.Diagnostic
	quiet    bool // a mistake was reported and the parser has not resynchronized yet
	unclosed bool // an unclosed block was reported; the blocks around it are unclosed too
	parens   int  // argument lists that are open at the current token
	// lexical is set when the statement being parsed holds a token the lexer reported.
	// Such a token, an unclosed string above all, has usually swallowed the brackets
	// that would close the statement, so recovery does not wait for them.
	lexical bool
}

// Parse builds the syntax tree of a file from its tokens.
func Parse(file source.File, toks []Token) (Tree, []diag.Diagnostic) {
	p := parser{file: file, toks: toks}
	p.tree = Tree{File: file, Nodes: []Node{{Kind: NodeNone}}, Lists: []int32{0}, Names: intern.New()}
	for _, tok := range toks {
		if tok.Bad {
			p.tree.Broken = true
		}
	}
	p.parseFile()
	return p.tree, p.diags
}

// ---- helpers

func (p *parser) tok() Token {
	return p.toks[p.pos]
}

func (p *parser) peek() Token {
	if p.pos+1 < len(p.toks) {
		return p.toks[p.pos+1]
	}
	return p.toks[len(p.toks)-1]
}

func (p *parser) advance() {
	if p.toks[p.pos].Bad {
		p.quiet = true
		p.lexical = true
	}
	if p.pos < len(p.toks)-1 {
		p.pos++
	}
}

func (p *parser) add(n Node) int32 {
	p.tree.Nodes = append(p.tree.Nodes, n)
	return int32(len(p.tree.Nodes) - 1)
}

func (p *parser) addList(items []int32) int32 {
	list := int32(len(p.tree.Lists))
	p.tree.Lists = append(p.tree.Lists, int32(len(items)))
	p.tree.Lists = append(p.tree.Lists, items...)
	return list
}

func (p *parser) bad(start int) int32 {
	return p.add(Node{Kind: NodeBad, Span: source.Span{Start: start, End: p.previousEnd(start)}})
}

// previousEnd returns where the token before the current one ends, but never less than
// the given offset.
func (p *parser) previousEnd(least int) int {
	if p.pos > 0 && p.toks[p.pos-1].Span.End > least {
		return p.toks[p.pos-1].Span.End
	}
	return least
}

func (p *parser) ident() int32 {
	tok := p.tok()
	name := p.tree.Names.Intern(p.file.Slice(tok.Span))
	p.advance()
	return p.add(Node{Kind: NodeIdent, Span: tok.Span, Name: name})
}

// fail reports a mistake, unless one was just reported or the lexer reported this token.
func (p *parser) fail(d diag.Diagnostic) {
	p.tree.Broken = true
	if p.quiet || p.tok().Bad {
		p.lexical = p.lexical || p.tok().Bad
		p.quiet = true
		return
	}
	p.quiet = true
	p.diags = append(p.diags, d)
}

// describe names a token the way a message should: by its text where that helps.
func (p *parser) describe(tok Token) string {
	switch {
	case tok.Kind == EOF:
		return "end of file"
	case tok.Kind == Semicolon && tok.Span.Start == tok.Span.End:
		return "end of line"
	case tok.Kind == Ident:
		return "identifier `" + p.file.Slice(tok.Span) + "`"
	case tok.Kind == Int || tok.Kind == Float || tok.Kind == Imaginary:
		return "number `" + p.file.Slice(tok.Span) + "`"
	case tok.Kind == String || tok.Kind == Rune:
		return tok.Kind.String()
	case tok.Kind.IsKeyword():
		return "keyword `" + tok.Kind.String() + "`"
	}
	return "`" + tok.Kind.String() + "`"
}

// expected builds the usual syntax error: what the grammar wants here and what is there.
func (p *parser) expected(what string, label string) diag.Diagnostic {
	return diag.Diagnostic{
		Code:    diag.UnexpectedToken,
		Message: "expected " + what + ", found " + p.describe(p.tok()),
		Primary: diag.Label{Span: p.tok().Span, Text: label},
	}
}

// unsupported reports a construct that is comeback but that this compiler cannot handle yet.
func (p *parser) unsupported(span source.Span, what string) {
	p.unsupportedWithHelp(span, what, []string{})
}

// unsupportedWithHelp is unsupported with advice on what to write instead.
func (p *parser) unsupportedWithHelp(span source.Span, what string, help []string) {
	p.fail(diag.Diagnostic{
		Code:    diag.NotImplemented,
		Message: what + " are not supported yet",
		Primary: diag.Label{Span: span, Text: "not supported by this version of cb"},
		Notes:   []string{"this is part of the comeback language, but this version of cb does not compile it yet"},
		Help:    help,
	})
}

// nameExpected reports that the keyword `package` or `func` is not followed by a name.
func (p *parser) nameExpected(after Token, what string, example string) {
	tok := p.tok()
	sameLine := tok.Kind != EOF && p.file.LineOf(tok.Span.Start) == p.file.LineOf(after.Span.Start)
	switch {
	case tok.Kind.IsKeyword() && sameLine:
		p.fail(diag.Diagnostic{
			Code:    diag.UnexpectedToken,
			Message: "`" + tok.Kind.String() + "` is a keyword and cannot be the name of a " + what,
			Primary: diag.Label{Span: tok.Span, Text: "expected the name of the " + what + " here"},
			Help:    []string{"keywords are reserved words of the language; choose another name"},
		})
		p.advance()
	case !sameLine:
		p.fail(diag.Diagnostic{
			Code:    diag.UnexpectedToken,
			Message: "missing " + what + " name",
			Primary: diag.Label{Span: after.Span, Text: "a name must follow on the same line, as in `" + example + "`"},
		})
	default:
		p.fail(p.expected("a "+what+" name", "the name of the "+what+" goes here"))
	}
}

// group returns the span from the opening bracket at the current token through the
// bracket that closes it, when that one is on the same line. Otherwise it returns the
// span of the opening bracket alone.
func (p *parser) group() source.Span {
	open := p.tok().Span
	line := p.file.LineOf(open.Start)
	depth := 0
	for i := p.pos; i < len(p.toks); i++ {
		tok := p.toks[i]
		if tok.Kind == EOF || p.file.LineOf(tok.Span.Start) != line {
			return open
		}
		switch tok.Kind {
		case LeftParen, LeftBracket, LeftBrace:
			depth++
		case RightParen, RightBracket, RightBrace:
			depth--
			if depth == 0 {
				return source.Span{Start: open.Start, End: tok.Span.End}
			}
		}
	}
	return open
}

// through returns the span from the current token to the last token before the next
// `{` on the same line, or of the current token alone when the line has no `{`.
func (p *parser) through() source.Span {
	first := p.tok().Span
	line := p.file.LineOf(first.Start)
	end := first.End
	for i := p.pos; i < len(p.toks); i++ {
		tok := p.toks[i]
		if tok.Kind == EOF || tok.Span.Start == tok.Span.End || p.file.LineOf(tok.Span.Start) != line {
			return first
		}
		if tok.Kind == LeftBrace {
			return source.Span{Start: first.Start, End: end}
		}
		end = tok.Span.End
	}
	return first
}

// isWord reports whether a token is the identifier with the given text. The comeback
// keywords (`or`, `extern`, `view` and the others) are contextual: the lexer returns
// them as identifiers and the parser recognizes them where they can occur.
func (p *parser) isWord(tok Token, word string) bool {
	return tok.Kind == Ident && p.file.Slice(tok.Span) == word
}

// startsExtern reports whether the current token starts an `extern` declaration.
// `extern` is a keyword only there: in front of `func` or `blocking`.
func (p *parser) startsExtern() bool {
	return p.isWord(p.tok(), "extern") && (p.peek().Kind == Func || p.isWord(p.peek(), "blocking"))
}

func startsDeclaration(k Kind) bool {
	return k == Func || k == Import || k == Var || k == Const || k == Type
}

// syncDeclaration skips to the next top level declaration.
func (p *parser) syncDeclaration() {
	p.parens = 0
	depth := 0
	for p.tok().Kind != EOF {
		switch k := p.tok().Kind; {
		case k == LeftBrace || k == LeftParen || k == LeftBracket:
			depth++
		case (k == RightBrace || k == RightParen || k == RightBracket) && depth > 0:
			depth--
		case depth == 0 && (startsDeclaration(k) || p.startsExtern()):
			return
		}
		p.advance()
	}
}

// syncStatement skips to the end of the current statement: a semicolon or the `}` of the
// enclosing block. A statement that starts with a keyword may hold written semicolons and
// whole blocks (`for i := 0; i < n; i++ { ... }`), so for those only the end of a line
// counts, once every bracket is closed.
func (p *parser) syncStatement(lineEndOnly bool) {
	parens := p.parens // an argument list that was left open still has to close
	if p.lexical {
		parens = 0
	}
	p.parens = 0
	braces := 0
	for {
		tok := p.tok()
		switch tok.Kind {
		case EOF:
			return
		case LeftBrace:
			braces++
		case LeftParen, LeftBracket:
			parens++
		case RightParen, RightBracket:
			if parens > 0 {
				parens--
			}
		case RightBrace:
			if braces == 0 {
				return
			}
			braces--
		case Semicolon:
			if braces == 0 && parens == 0 && (!lineEndOnly || tok.Span.Start == tok.Span.End) {
				return
			}
		}
		p.advance()
	}
}

// ---- SourceFile = PackageClause ";" { TopLevelDecl ";" } .

func (p *parser) parseFile() {
	p.packageClause()
	decls := []int32{}
	for p.tok().Kind != EOF {
		p.quiet = false
		tok := p.tok()
		switch {
		case tok.Kind == Semicolon:
			p.advance()
		case tok.Kind == Func:
			decl, ok := p.funcDecl()
			if !ok {
				p.syncDeclaration()
				continue
			}
			decls = append(decls, decl)
			if p.tok().Kind != Semicolon && p.tok().Kind != EOF {
				p.fail(p.expected("the end of the line", "a declaration must end before the next one starts"))
			}
		case tok.Kind == Import:
			p.unsupportedWithHelp(tok.Span, "`import` declarations", []string{
				"to print a line, call the builtin `println`, which needs no import",
			})
			p.advance()
			p.syncDeclaration()
		case startsDeclaration(tok.Kind):
			p.unsupported(tok.Span, "`"+tok.Kind.String()+"` declarations")
			p.advance()
			p.syncDeclaration()
		case p.startsExtern():
			p.unsupported(tok.Span, "`extern` declarations")
			p.advance()
			if p.isWord(p.tok(), "blocking") {
				p.advance()
			}
			if p.tok().Kind == Func {
				p.advance()
			}
			p.syncDeclaration()
		case tok.Kind == RightBrace || tok.Kind == RightParen || tok.Kind == RightBracket:
			text := "`" + tok.Kind.String() + "`"
			p.fail(diag.Diagnostic{
				Code:    diag.UnexpectedToken,
				Message: "unexpected " + text,
				Primary: diag.Label{Span: tok.Span, Text: "this " + text + " does not close anything"},
				Help:    []string{"remove it, or add the opening bracket it was meant to close"},
			})
			p.advance()
			p.syncDeclaration()
		default:
			d := p.expected("a declaration", "only declarations can appear at the top level of a file")
			if tok.Kind == Ident || tok.Kind == String {
				d.Help = []string{"statements belong inside a function, such as `func main() { ... }`"}
			}
			p.fail(d)
			p.advance()
			p.syncDeclaration()
		}
	}
	end := p.tok().Span.End
	p.tree.Root = p.add(Node{Kind: NodeFile, Span: source.Span{Start: 0, End: end}, A: p.addList(decls)})
}

// PackageClause = "package" identifier .
func (p *parser) packageClause() {
	if p.tok().Kind != Package {
		p.fail(diag.Diagnostic{
			Code:    diag.MissingPackage,
			Message: "missing package clause",
			Primary: diag.Label{Span: p.tok().Span, Text: "expected `package` before this"},
			Notes:   []string{"every source file begins by naming its package"},
			Help:    []string{"for a program, make `package main` the first line of the file"},
		})
		p.syncDeclaration()
		return
	}
	keyword := p.tok()
	p.advance()
	if p.tok().Kind != Ident {
		p.nameExpected(keyword, "package", "package main")
		p.syncDeclaration()
		return
	}
	p.tree.Package = p.ident()
	if p.tok().Kind != Semicolon && p.tok().Kind != EOF {
		p.fail(p.expected("the end of the line", "the package clause ends after the package name"))
		p.syncDeclaration()
	}
}

// FunctionDecl = "func" identifier Signature Block .
// Signature    = "(" ")" .
func (p *parser) funcDecl() (int32, bool) {
	keyword := p.tok()
	start := keyword.Span.Start
	p.advance()
	if p.tok().Kind == LeftParen {
		p.unsupported(p.group(), "methods")
		return 0, false
	}
	if p.tok().Kind != Ident {
		p.nameExpected(keyword, "function", "func main() {}")
		return 0, false
	}
	name := p.ident()
	if p.tok().Kind == LeftBracket {
		p.unsupported(p.group(), "type parameters")
		return 0, false
	}
	if p.tok().Kind != LeftParen {
		p.fail(p.expected("`(`", "a function name is followed by its parameter list"))
		return 0, false
	}
	open := p.tok()
	list := p.group()
	p.advance()
	if p.tok().Kind != RightParen {
		if k := p.tok().Kind; k == EOF || k == Semicolon || k == LeftBrace {
			d := p.expected("`)`", "the parameter list is still open here")
			d.Related = []diag.Label{{Span: open.Span, Text: "this `(` is not closed"}}
			p.fail(d)
		} else {
			p.unsupported(list, "function parameters")
		}
		return 0, false
	}
	signatureEnd := p.tok().Span.End
	p.advance()

	switch tok := p.tok(); {
	case tok.Kind == LeftBrace:
	case tok.Kind == Semicolon && tok.Span.Start == tok.Span.End && p.peek().Kind == LeftBrace:
		brace := p.peek()
		p.fail(diag.Diagnostic{
			Code:    diag.UnexpectedToken,
			Message: "the `{` of a function body must be on the same line as the signature",
			Primary: diag.Label{Span: brace.Span, Text: "this `{` starts a new line"},
			Related: []diag.Label{{Span: tok.Span, Text: "a line break here ends the declaration"}},
			Fixes: []diag.Fix{{
				Span:        source.Span{Start: start, End: brace.Span.End},
				Replacement: p.file.Slice(source.Span{Start: start, End: signatureEnd}) + " {",
				Text:        "move the `{` up",
			}},
		})
		return 0, false
	case tok.Kind == Semicolon || tok.Kind == EOF:
		p.fail(diag.Diagnostic{
			Code:    diag.UnexpectedToken,
			Message: "function `" + p.tree.Name(name) + "` has no body",
			Primary: diag.Label{Span: source.Span{Start: start, End: signatureEnd}, Text: "expected `{` after this"},
			Help:    []string{"a function needs a body, even an empty one: `func " + p.tree.Name(name) + "() {}`"},
		})
		return 0, false
	case tok.Kind == LeftParen:
		p.unsupported(p.group(), "function results")
		return 0, false
	default:
		p.unsupported(p.through(), "function results")
		return 0, false
	}
	body := p.block()
	return p.add(Node{Kind: NodeFuncDecl, Span: source.Span{Start: start, End: p.previousEnd(start)}, A: name, B: body}), true
}

// Block = "{" { Statement ";" } "}" .
// The semicolon before the closing brace may be left out.
func (p *parser) block() int32 {
	open := p.tok()
	p.advance()
	stmts := []int32{}
	for p.tok().Kind != RightBrace {
		p.quiet = false
		p.lexical = false
		if p.tok().Kind == EOF {
			if !p.unclosed {
				p.fail(diag.Diagnostic{
					Code:    diag.UnexpectedToken,
					Message: "expected `}`, found end of file",
					Primary: diag.Label{Span: open.Span, Text: "this `{` has no matching `}`"},
					Help:    []string{"add `}` where the block ends"},
				})
			}
			p.tree.Broken = true
			p.unclosed = true
			break
		}
		if p.tok().Kind == Semicolon {
			p.advance()
			continue
		}
		stmts = append(stmts, p.statement())
		if k := p.tok().Kind; k != Semicolon && k != RightBrace && k != EOF {
			p.fail(p.expected("the end of the statement", "a new statement must start on a new line, or after `;`"))
			p.syncStatement(false)
		}
	}
	if p.tok().Kind == RightBrace {
		p.advance()
	}
	return p.add(Node{Kind: NodeBlock, Span: source.Span{Start: open.Span.Start, End: p.previousEnd(open.Span.End)}, A: p.addList(stmts)})
}

func startsStatementKeyword(k Kind) bool {
	switch k {
	case If, For, Switch, Select, Return, Break, Continue, Goto, Fallthrough, Defer, Go, Var, Const, Type:
		return true
	}
	return false
}

func isBinaryOperator(k Kind) bool {
	switch k {
	case Add, Sub, Mul, Quo, Rem, And, Or, Xor, Shl, Shr, AndNot, LogicalAnd, LogicalOr,
		Equal, NotEqual, Less, LessEqual, Greater, GreaterEqual:
		return true
	}
	return false
}

func isAssignment(k Kind) bool {
	switch k {
	case Assign, Define, AddAssign, SubAssign, MulAssign, QuoAssign, RemAssign, AndAssign,
		OrAssign, XorAssign, ShlAssign, ShrAssign, AndNotAssign, Inc, Dec, Comma:
		return true
	}
	return false
}

// Statement      = ExpressionStmt | Block .
// ExpressionStmt = Expression .
func (p *parser) statement() int32 {
	tok := p.tok()
	start := tok.Span.Start
	if tok.Kind == LeftBrace {
		return p.block()
	}
	if startsStatementKeyword(tok.Kind) {
		p.unsupported(tok.Span, "`"+tok.Kind.String()+"` statements")
		p.syncStatement(true)
		return p.bad(start)
	}
	expr, ok := p.expression("a statement")
	if ok {
		switch k := p.tok().Kind; {
		case k == Inc || k == Dec:
			p.unsupported(p.tok().Span, "`++` and `--` statements")
			ok = false
		case k == Define:
			p.unsupported(p.tok().Span, "variable declarations")
			ok = false
		case isAssignment(k):
			p.unsupported(p.tok().Span, "assignments")
			ok = false
		case k == Colon:
			p.unsupported(p.tok().Span, "labels")
			ok = false
		case k == Arrow:
			p.unsupported(p.tok().Span, "channel operations")
			ok = false
		}
	}
	if !ok {
		p.syncStatement(false)
		return p.bad(start)
	}
	return p.add(Node{Kind: NodeExprStmt, Span: p.tree.Nodes[expr].Span, A: expr})
}

// Expression  = PrimaryExpr .
// PrimaryExpr = Operand { Arguments } .
// Operand     = identifier | string_lit .
//
// The argument says what the expression is, for the message when there is none.
func (p *parser) expression(what string) (int32, bool) {
	tok := p.tok()
	node := int32(0)
	switch tok.Kind {
	case Ident:
		node = p.ident()
	case String:
		p.advance()
		node = p.add(Node{Kind: NodeString, Span: tok.Span})
	case Int, Float, Imaginary:
		p.unsupported(tok.Span, "number literals")
		return 0, false
	case Rune:
		p.unsupported(tok.Span, "character literals")
		return 0, false
	case LeftParen:
		p.unsupported(tok.Span, "parenthesized expressions")
		return 0, false
	case Func:
		p.unsupported(tok.Span, "function literals")
		return 0, false
	case Add, Sub, Not, Xor, Mul, And, Arrow, Tilde:
		p.unsupported(tok.Span, "unary operators")
		return 0, false
	case LeftBracket, Struct, Map, Chan, Interface:
		p.unsupported(tok.Span, "composite literals")
		return 0, false
	default:
		p.fail(p.expected(what, "this cannot start "+what))
		return 0, false
	}
	for {
		switch tok := p.tok(); {
		case tok.Kind == LeftParen:
			call, ok := p.arguments(node)
			if !ok {
				return 0, false
			}
			node = call
		case tok.Kind == Period:
			span := tok.Span
			if next := p.peek(); next.Kind == Ident && next.Span.Start == span.End {
				span.End = next.Span.End
			}
			help := []string{}
			if p.tree.Nodes[node].Kind == NodeIdent && p.tree.Name(node) == "fmt" {
				help = append(help, "to print a line, call the builtin `println`, as in `println(\"Hello\")`")
			}
			p.unsupportedWithHelp(span, "selectors (`x.y`)", help)
			return 0, false
		case tok.Kind == LeftBracket:
			p.unsupported(tok.Span, "index expressions")
			return 0, false
		case isBinaryOperator(tok.Kind):
			p.unsupported(tok.Span, "operators")
			return 0, false
		case tok.Kind == Question:
			p.unsupported(tok.Span, "`?` expressions")
			return 0, false
		case p.isWord(tok, "or"):
			// Two operands never stand side by side, so after an operand this is the
			// keyword and not a name.
			p.unsupported(tok.Span, "`or` expressions")
			return 0, false
		default:
			return node, true
		}
	}
}

// Arguments = "(" [ Expression { "," Expression } [ "," ] ] ")" .
func (p *parser) arguments(callee int32) (int32, bool) {
	open := p.tok()
	p.advance()
	p.parens++
	args := []int32{}
	for p.tok().Kind != RightParen {
		arg, ok := p.expression("an expression")
		if !ok {
			return 0, false
		}
		args = append(args, arg)
		switch tok := p.tok(); {
		case tok.Kind == Comma:
			p.advance()
		case tok.Kind == RightParen:
		case tok.Kind == Ellipsis:
			p.unsupported(tok.Span, "variadic arguments")
			return 0, false
		default:
			d := p.expected("`,` or `)`", "the argument list is still open here")
			d.Related = []diag.Label{{Span: open.Span, Text: "the argument list starts here"}}
			lineEnd := tok.Kind == Semicolon && tok.Span.Start == tok.Span.End
			switch {
			case lineEnd && p.peek().Kind == RightParen:
				d.Notes = []string{"a line that ends with a value ends the statement, so the `)` on the next line comes too late"}
				d.Fixes = []diag.Fix{{Span: tok.Span, Replacement: ",", Text: "add a comma after the last argument"}}
			case lineEnd:
				d.Help = []string{"close the list with `)`, or end the line with `,` if more arguments follow on the next line"}
			case tok.Kind == Ident || tok.Kind == String || tok.Kind == Int || tok.Kind == Float || tok.Kind == Rune:
				// The comma goes right after the argument before it, as gofmt would put it.
				after := p.previousEnd(0)
				d.Fixes = []diag.Fix{{
					Span:        source.Span{Start: after, End: after},
					Replacement: ",",
					Text:        "separate the arguments with a comma",
				}}
			}
			p.fail(d)
			return 0, false
		}
	}
	end := p.tok().Span.End
	p.advance()
	p.parens--
	span := source.Span{Start: p.tree.Nodes[callee].Span.Start, End: end}
	return p.add(Node{Kind: NodeCall, Span: span, A: callee, B: p.addList(args)}), true
}
