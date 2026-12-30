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
	parens   int  // parentheses and square brackets that are open at the current token
	inRecv   bool // the receiver of a method is being parsed
	braces   int  // braces of composite literals and struct types that are open there
	// lexical is set when the statement being parsed holds a token the lexer reported.
	// Such a token, an unclosed string above all, has usually swallowed the brackets
	// that would close the statement, so recovery does not wait for them.
	lexical bool
	// noLit is set while the header of an `if`, `for` or `switch` is parsed. There a `{`
	// after a name opens the statement's block and not a composite literal, as in Go.
	noLit bool
	// assignAt is where the operator of the assignment parsed last stands, for the
	// messages about an assignment in a place that cannot have one.
	assignAt source.Span
	// noResult is set in the body of a function whose signature has neither a result nor an
	// error: a `return` there has no value.
	noResult bool
	// ofOr is set in front of the block of an `or`, for its statements, and valued in front of
	// a statement that stands in such a block itself: a list of values may end the block.
	ofOr   bool
	valued bool
	// ofC is set while the signature of an `extern` function is parsed, where a C
	// programmer writes the last parameter as C does, `...` alone.
	ofC bool

	// hasName is set while the parameters of a function or method that is declared are parsed, and dots is set by
	// a list of parameters that ends in `...` alone, as that of a function of C may.
	hasName bool
	dots    bool
	// listParens and listBraces are the counts of open brackets and braces right inside
	// the innermost `[` that follows an operand, and -1 outside one. There a `?` after
	// `G[int]` makes an optional type, where the checker says what `G` is.
	listParens int
	listBraces int
	// readsC is set once the file that is parsed imports a header of C, whose names may be
	// keywords of comeback.
	readsC bool
}

// contextual lists the words comeback adds to Go's keywords. They are keywords only where
// the grammar expects them; the lexer returns them as identifiers.
var contextual = []string{"inout", "sink", "view", "from", "shared", "or", "extern", "blocking", "enum", "unsafe", "mutating", "once"}

// Parse builds the syntax tree of a build from its tokens: one file, or the files of a
// program one after the other, each ended by its EOF token. The parser never looks
// from one file into the next.
func Parse(file source.File, toks []Token) (Tree, []diag.Diagnostic) {
	p := parser{file: file, listParens: -1, listBraces: -1}
	p.tree = Tree{File: file, Nodes: []Node{{Kind: NodeNone}}, Lists: []int32{0}, Names: intern.New(), Files: []FileRoot{}, Marks: []Mark{}, Directives: []Directive{}}
	part := []Token{}
	for _, tok := range toks {
		if tok.Bad {
			p.tree.Broken = true
		}
		part = append(part, tok)
		if tok.Kind != EOF {
			continue
		}
		p.toks = part
		part = []Token{}
		p.pos = 0
		p.quiet = false
		p.unclosed = false
		p.readsC = false
		p.tree.Files = append(p.tree.Files, p.parseFile())
	}
	if len(p.tree.Files) > 0 {
		p.tree.Root = p.tree.Files[0].Root
		p.tree.Package = p.tree.Files[0].Package
	}
	return p.tree, p.diags
}

// ---- helpers

func (p *parser) tok() Token {
	return p.toks[p.pos]
}

func (p *parser) peek() Token {
	return p.peekAt(1)
}

// peekAt returns the token n places after the current one, or the end of file.
func (p *parser) peekAt(n int) Token {
	if p.pos+n < len(p.toks) {
		return p.toks[p.pos+n]
	}
	return p.toks[len(p.toks)-1]
}

// span returns the span from an offset to the end of the token before the current one.
func (p *parser) span(start int) source.Span {
	return source.Span{Start: start, End: p.previousEnd(start)}
}

// start returns where a node begins.
func (p *parser) start(node int32) int {
	return p.tree.Nodes[node].Span.Start
}

// expect consumes a token of the given kind. When another token is there it reports
// that, with the label saying why the token was needed.
func (p *parser) expect(kind Kind, label string) bool {
	if p.tok().Kind == kind {
		p.advance()
		return true
	}
	p.fail(p.expected("`"+kind.String()+"`", label))
	return false
}

// written reports whether a token is a semicolon that stands in the source, as opposed
// to one the lexer inserted at the end of a line.
func written(tok Token) bool {
	return tok.Kind == Semicolon && tok.Span.End > tok.Span.Start
}

// lineEnd reports whether a token is a semicolon the lexer inserted at the end of a line.
func lineEnd(tok Token) bool {
	return tok.Kind == Semicolon && tok.Span.End == tok.Span.Start
}

// blank reports whether the source between two offsets holds only white space, so that a
// fix may replace it without losing a comment.
func (p *parser) blank(from int, to int) bool {
	for _, c := range p.file.Slice(source.Span{Start: from, End: to}) {
		if c != ' ' && c != '\t' && c != '\r' && c != '\n' {
			return false
		}
	}
	return true
}

// separator stands after an item of a list in brackets. It consumes a comma, or leaves
// the closing bracket to the caller. Anything else is reported: list names the list
// ("argument list") and item one of its members ("argument").
func (p *parser) separator(open Token, list string, item string, closer Kind) bool {
	tok := p.tok()
	if tok.Kind == Comma {
		p.advance()
		return true
	}
	if tok.Kind == closer {
		return true
	}
	closing := "`" + closer.String() + "`"
	d := p.expected("`,` or "+closing, "the "+list+" is still open here")
	d.Related = []diag.Label{{Span: open.Span, Text: "the " + list + " starts here"}}
	help := ""
	if item == "parameter" {
		help = p.wordAstray()
	}
	switch {
	case help != "":
		d.Help = []string{help}
	case lineEnd(tok) && p.peek().Kind == closer:
		d.Notes = []string{"a line that ends with a value ends the statement, so the " + closing + " on the next line comes too late"}
		d.Fixes = []diag.Fix{{Span: tok.Span, Replacement: ",", Text: "add a comma after the last " + item}}
	case lineEnd(tok):
		d.Help = []string{"close the list with " + closing + ", or end the line with `,` if more " + item + "s follow on the next line"}
		p.abandon(open)
	case tok.Kind == Ident || tok.Kind == String || tok.Kind == Int || tok.Kind == Float || tok.Kind == Rune:
		// The comma goes right after the item before it, as gofmt would put it.
		after := p.previousEnd(0)
		d.Fixes = []diag.Fix{{
			Span:        source.Span{Start: after, End: after},
			Replacement: ",",
			Text:        "separate the " + item + "s with a comma",
		}}
	}
	p.fail(d)
	return false
}

// wordAstray returns what to write where a list of parameters breaks off at a `once` or a
// `mutating` that does not stand in front of `func`, or "" where it breaks off elsewhere.
func (p *parser) wordAstray() string {
	if p.pos < 2 {
		return ""
	}
	tok, last, before := p.tok(), p.toks[p.pos-1], p.toks[p.pos-2]
	switch {
	case p.funcWord(last) != 0 && p.isMode(tok):
		// `f once sink func()`
		word, mode := p.file.Slice(last.Span), p.file.Slice(tok.Span)
		return "the mode comes first, as in `f " + mode + " " + word + " func()`"
	case p.funcWord(last) != 0 && (tok.Kind == Ident && !p.nameWithType() || tok.Kind == LeftParen):
		// `f once Callback`, `f once (func())`. In `a once b int` a type that is declared
		// under the name stands between two parameters, and what is missing is a comma.
		word := p.file.Slice(last.Span)
		return "`" + word + "` stands only in front of `func`: write the type of the function out, as in `f " + word + " func()`"
	case p.funcWord(before) != 0 && last.Kind == Ident && tok.Kind == Func:
		// `once f func()`
		word := p.file.Slice(before.Span)
		return "`" + word + "` stands in front of `func`, after the name, as in `" + p.file.Slice(last.Span) + " " + word + " func()`"
	}
	return ""
}

// abandon is called when a line ends inside a bracket that was opened on that same
// line. Such a bracket was most likely never closed, so recovery stops waiting for its
// closing bracket, which would otherwise be taken from the code that follows.
func (p *parser) abandon(open Token) {
	if !lineEnd(p.tok()) || p.file.LineOf(open.Span.Start) != p.file.LineOf(p.tok().Span.Start) {
		return
	}
	if open.Kind == LeftBrace {
		if p.braces > 0 {
			p.braces--
		}
		return
	}
	if p.parens > 0 {
		p.parens--
	}
}

// valueAfter checks that an expression can start at the current token, right after an
// operator or a comma that needs a value on its right.
func (p *parser) valueAfter(op Token) bool {
	if p.tok().Kind == LeftBrace || p.startsExpression(p.tok()) {
		return true
	}
	p.noValueAfter(op)
	return false
}

// noValueAfter reports that no expression starts at the current token, right after an
// operator. An operand of an operator is never a literal without its type, so a `{`
// there is reported too.
func (p *parser) noValueAfter(op Token) {
	text := "`" + op.Kind.String() + "`"
	d := p.expected("a value after "+text, "this cannot start an expression")
	d.Related = []diag.Label{{Span: op.Span, Text: "this " + text + " needs a value on its right"}}
	p.fail(d)
}

// openBrace checks that the block of a function or statement starts at the current
// token. A `{` that was put on the next line gets its own message, and the block is
// parsed all the same. Anything else is left to the caller, which knows what to say.
// what names the construct ("a function body"), header what the brace must follow ("the
// signature"), and ends what the line break ended.
func (p *parser) openBrace(start int, what string, header string, ends string) bool {
	tok := p.tok()
	if tok.Kind == LeftBrace {
		return true
	}
	if lineEnd(tok) && p.peek().Kind == LeftBrace {
		brace := p.peek()
		headerEnd := p.previousEnd(start)
		d := diag.Diagnostic{
			Code:    diag.UnexpectedToken,
			Message: "the `{` of " + what + " must be on the same line as " + header,
			Primary: diag.Label{Span: brace.Span, Text: "this `{` starts a new line"},
			Related: []diag.Label{{Span: tok.Span, Text: "a line break here ends the " + ends}},
		}
		if p.blank(headerEnd, brace.Span.Start) {
			d.Fixes = []diag.Fix{{
				Span:        source.Span{Start: start, End: brace.Span.End},
				Replacement: p.file.Slice(source.Span{Start: start, End: headerEnd}) + " {",
				Text:        "move the `{` up",
			}}
		}
		p.fail(d)
		p.advance()
		return true
	}
	return false
}

// unclosedBlock reports a `{` that the end of the file leaves open, once for a file.
func (p *parser) unclosedBlock(open Token) {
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

// failParsed reports a mistake in something that is parsed already, so the message is
// added whatever the token at hand is.
func (p *parser) failParsed(d diag.Diagnostic) {
	p.tree.Broken = true
	if p.quiet {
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
	d := diag.Diagnostic{
		Code:    diag.UnexpectedToken,
		Message: "expected " + what + ", found " + p.describe(p.tok()),
		Primary: diag.Label{Span: p.tok().Span, Text: label},
	}
	if p.tok().Kind == Period && p.peek().Kind.IsKeyword() {
		// `var x lib.map`: a type was read as far as the name of its package.
		d.Message = "expected a name after `.`, found " + p.describe(p.peek())
		d.Primary = diag.Label{Span: p.peek().Span, Text: "a name goes here"}
	}
	p.nameOfC(&d)
	if p.tok().Kind == Tilde && len(what) >= 6 && what[:6] == "a type" {
		// `var n ~int`: a term of a constraint where a type is read.
		d.Notes = []string{"`~T` stands for every type whose underlying type is `T`, and is no type itself; it is written in a constraint only: in the union of an interface, or after the name of a type parameter"}
	}
	if k := p.kindAt(p.pos + 1); p.tok().Kind == Arrow && (k == Int || k == Float || k == Ident) && p.pos > 0 && p.kindAt(p.pos-1) != String {
		p.comparesBelow(&d, p.tok().Span)
	}
	p.partOfOr(&d)
	return d
}

// nameOfC offers the spelling that a name of C has where the name is a keyword of comeback:
// behind a dot, and before the colon in a composite literal.
func (p *parser) nameOfC(d *diag.Diagnostic) {
	if !p.readsC || p.pos == 0 {
		return
	}
	name := p.tok()
	before := p.kindAt(p.pos - 1)
	switch {
	case name.Kind == Period:
		name = p.peek()
	case before == Period:
	case (before == LeftBrace || before == Comma) && p.peek().Kind == Colon:
	default:
		return
	}
	switch name.Kind {
	case Chan, Defer, Fallthrough, Func, Go, Import, Interface, Map, Package, Range, Select, Type, Var:
	default:
		// The other keywords are keywords of C too, so nothing there has such a name.
		return
	}
	word := name.Kind.String()
	d.Notes = []string{"a name of C that is a keyword of comeback is written with a `_` behind it"}
	d.Fixes = []diag.Fix{{Span: name.Span, Replacement: word + "_", Text: "write `" + word + "_` if a header declares `" + word + "`"}}
}

// partOfOr offers the parentheses where a part is read of what an `or` with a block gives, or that is
// called, as in `x or { return }.name`: a block ends the expression.
func (p *parser) partOfOr(d *diag.Diagnostic) {
	k := p.tok().Kind
	if k != Period && k != LeftBracket && k != LeftParen || p.pos == 0 || p.kindAt(p.pos-1) != RightBrace {
		return
	}
	end := p.toks[p.pos-1].Span.End
	if k != Period && p.tok().Span.Start != end {
		return // it may begin a statement of its own, where a period never does
	}
	for i := len(p.tree.Nodes) - 1; i > 0; i-- {
		n := p.tree.Nodes[i]
		if n.Kind != NodeOr || n.Span.End != end || p.tree.Nodes[n.C].Kind != NodeBlock {
			continue
		}
		if p.partWritten() {
			d.Primary.Text = "the block before it ends the expression"
			d.Help = []string{"to change a part of what a variable holds, borrow that first, as in `v := &x or { return }`, and write to the part of `v`"}
			return
		}
		does := "read a part of what it gives"
		if k == LeftParen {
			does = "call what it gives"
		}
		d.Primary.Text = "the block before it ends the expression"
		d.Fixes = []diag.Fix{{Span: n.Span, Replacement: "(" + p.file.Slice(n.Span) + ")", Text: "write parentheses around the `or` to " + does}}
		return
	}
}

// partWritten reports whether the parts that are read from here on are written to: whether `=`, `+=`,
// `++` or the like follows them.
func (p *parser) partWritten() bool {
	open := 0
	for i := p.pos; ; i++ {
		switch k := p.kindAt(i); k {
		case LeftBracket, LeftParen:
			open++
		case RightBracket, RightParen:
			open--
			if open < 0 {
				return false
			}
		case EOF, LeftBrace, RightBrace, Semicolon:
			return false
		case Period, Ident:
		default:
			if open == 0 {
				return isAssignOp(k) || k == Inc || k == Dec
			}
		}
	}
}

// comparesBelow offers a comparison with a negative value where `<-` is read as one word and
// something follows it at once, as in `x<-1`. at is that word.
func (p *parser) comparesBelow(d *diag.Diagnostic, at source.Span) {
	if at.End < len(p.file.Text) && p.file.Text[at.End] != ' ' {
		d.Fixes = append(d.Fixes, diag.Fix{Span: at, Replacement: "< -", Text: "to compare with a negative value, put a space between `<` and `-`"})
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

// afterBrackets returns the token after the bracket that closes the one at offset from
// the current token, or the end of the file when it is not closed.
func (p *parser) afterBrackets(offset int) Token {
	depth := 0
	for i := p.pos + offset; i < len(p.toks); i++ {
		switch p.toks[i].Kind {
		case LeftParen, LeftBracket, LeftBrace:
			depth++
		case RightParen, RightBracket, RightBrace:
			depth--
			if depth == 0 && i+1 < len(p.toks) {
				return p.toks[i+1]
			}
		case EOF:
			return p.toks[i]
		}
	}
	return p.toks[len(p.toks)-1]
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

// mark records what the parser reads the current token as, for Classify.
func (p *parser) mark(class Class) {
	p.tree.Marks = append(p.tree.Marks, Mark{At: p.tok().Span.Start, Class: class})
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

// startsUnsafeFunc reports whether the current token starts the declaration of a
// function that only an `unsafe` block may call. `unsafe` is a keyword there, in front
// of `func`, and where it opens a block.
func (p *parser) startsUnsafeFunc() bool {
	return p.isWord(p.tok(), "unsafe") && p.peek().Kind == Func
}

func startsDeclaration(k Kind) bool {
	return k == Func || k == Import || k == Var || k == Const || k == Type
}

// syncDeclaration skips to the next top level declaration.
//
// A declaration starts a line. Inside brackets that are still open only a keyword in the
// first column counts: `type` may be a mistake inside a struct type, but a bracket that
// was never closed must not swallow the declarations after it.
func (p *parser) syncDeclaration() {
	depth := p.parens + p.braces
	if p.lexical {
		depth = 0
	}
	p.parens = 0
	p.braces = 0
	for p.tok().Kind != EOF {
		tok := p.tok()
		k := tok.Kind
		if (startsDeclaration(k) || p.startsExtern() || p.startsUnsafeFunc()) && p.startsLine() {
			start := tok.Span.Start
			if depth == 0 || start == 0 || p.file.Text[start-1] == '\n' {
				return
			}
		}
		switch {
		case k == LeftBrace || k == LeftParen || k == LeftBracket:
			depth++
		case (k == RightBrace || k == RightParen || k == RightBracket) && depth > 0:
			depth--
		}
		p.advance()
	}
}

// startsLine reports whether the current token is the first of a statement or
// declaration: the first of the file, or one that follows a semicolon or a `}`.
func (p *parser) startsLine() bool {
	if p.pos == 0 {
		return true
	}
	k := p.toks[p.pos-1].Kind
	return k == Semicolon || k == RightBrace
}

// syncStatement skips to the end of the current statement: a semicolon or the `}` of the
// enclosing block. A statement that starts with a keyword may hold written semicolons and
// whole blocks (`for i := 0; i < n; i++ { ... }`), so for those only the end of a line
// counts, once every bracket is closed.
func (p *parser) syncStatement(lineEndOnly bool) {
	parens := p.parens // a bracket that was left open still has to close
	braces := p.braces
	if p.lexical {
		parens = 0
		braces = 0
	}
	p.parens = 0
	p.braces = 0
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

// ---- SourceFile = PackageClause ";" { ImportDecl ";" } { TopLevelDecl ";" } .

func (p *parser) parseFile() FileRoot {
	begin := p.file.Part(p.toks[0].Span.Start).Start
	name := p.packageClause()
	decls := []int32{}
	// other is the first declaration of the file that is no import: the imports of a
	// file stand before everything else it declares.
	other := Token{}
	for p.tok().Kind != EOF {
		p.quiet = false
		p.lexical = false
		p.parens = 0
		p.braces = 0
		p.noLit = false
		tok := p.tok()
		switch {
		case tok.Kind == Semicolon:
			p.advance()
		case tok.Kind == Func:
			if other.Kind == EOF {
				other = tok
			}
			decl, ok := p.funcDecl(tok.Span.Start, 0)
			if !ok {
				p.syncDeclaration()
				continue
			}
			decls = append(decls, decl)
			p.endOfDeclaration()
		case p.startsUnsafeFunc():
			if other.Kind == EOF {
				other = p.peek()
			}
			p.mark(ClassContextual)
			p.advance()
			decl, ok := p.funcDecl(tok.Span.Start, FlagUnsafe)
			if !ok {
				p.syncDeclaration()
				continue
			}
			decls = append(decls, decl)
			p.endOfDeclaration()
		case tok.Kind == Const || tok.Kind == Var || tok.Kind == Type:
			if other.Kind == EOF {
				other = tok
			}
			decl, ok := p.declaration()
			if !ok {
				p.syncDeclaration()
				continue
			}
			decls = append(decls, decl)
			p.endOfDeclaration()
		case tok.Kind == Import:
			decl, ok := p.importDecl()
			if !ok {
				p.syncDeclaration()
				continue
			}
			if other.Kind != EOF {
				word := "`" + other.Kind.String() + "`"
				p.failParsed(diag.Diagnostic{
					Code:    diag.UnexpectedToken,
					Message: "an `import` declaration stands before the other declarations of its file",
					Primary: diag.Label{Span: tok.Span, Text: "this import comes after a declaration"},
					Related: []diag.Label{{Span: other.Span, Text: "the " + word + " declaration that comes first"}},
					Notes:   []string{"a file names what it imports at its top, right after the package clause, so that one look there says what the file depends on"},
					Help:    []string{"move the import above the first declaration of the file"},
				})
			}
			decls = append(decls, decl)
			p.endOfDeclaration()
		case p.startsExtern():
			if other.Kind == EOF {
				other = p.peek()
			}
			decl, ok := p.externDecl()
			if !ok {
				p.syncDeclaration()
				continue
			}
			decls = append(decls, decl)
			p.endOfDeclaration()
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
			switch {
			case (p.isWord(tok, "unsafe") || p.isWord(tok, "extern")) && p.peek().Kind == Ident && p.peekAt(2).Kind == LeftParen:
				// `unsafe poke() { }`: the word without the `func` it stands before.
				word := p.file.Slice(tok.Span)
				d = p.expected("`func` after `"+word+"`", "`"+word+"` stands before the `func` of a function declaration")
				d.Primary.Span = p.peek().Span
				d.Message = "expected `func` after `" + word + "`, found " + p.describe(p.peek())
				d.Fixes = []diag.Fix{{Span: source.Span{Start: p.peek().Span.Start, End: p.peek().Span.Start}, Replacement: "func ", Text: "write `func` before the name"}}
			case p.isWord(tok, "blocking") && (p.isWord(p.peek(), "extern") || p.peek().Kind == Func):
				// The word before the `extern` that it stands behind, or without it.
				d.Primary.Text = "`blocking` stands between `extern` and `func`"
				end := tok.Span.End
				if p.peek().Kind != Func {
					p.advance()
					end = p.tok().Span.End
				}
				d.Fixes = []diag.Fix{{Span: source.Span{Start: tok.Span.Start, End: end}, Replacement: "extern blocking", Text: "write it there"}}
				p.advance() // the declaration is told of once
			case p.isWord(tok, "extern") && p.peek().Kind == Ident && p.peekAt(2).Kind == Func:
				p.advance()
				word := p.file.Slice(p.tok().Span)
				d = p.expected("`func` or `blocking`", "between `extern` and `func` stands `blocking`, or nothing")
				if len(word) > 3 && word[:3] == "blo" {
					d.Fixes = []diag.Fix{{Span: p.tok().Span, Replacement: "blocking", Text: "write `blocking`"}}
				} else {
					d.Help = []string{"take `" + word + "` away: `extern func` declares a function of C, and `extern blocking func` one that may wait for long"}
				}
				p.advance()
			case tok.Kind == Ident && p.peek().Kind == Define:
				name := p.file.Slice(tok.Span)
				d.Help = []string{"`:=` declares a variable inside a function; at the top level write `var " + name + " = ...`"}
			case tok.Kind == Ident || tok.Kind == String:
				d.Help = []string{"statements belong inside a function, such as `func main() { ... }`"}
			}
			p.fail(d)
			p.advance()
			p.syncDeclaration()
		}
	}
	p.directives(decls)
	end := p.tok().Span.End
	root := p.add(Node{Kind: NodeFile, Span: source.Span{Start: begin, End: end}, A: p.addList(decls)})
	return FileRoot{Root: root, Package: name}
}

// endOfDeclaration checks that a top level declaration is followed by the end of its line.
func (p *parser) endOfDeclaration() {
	if p.tok().Kind != Semicolon && p.tok().Kind != EOF {
		p.fail(p.expected("the end of the line", "a declaration must end before the next one starts"))
		p.syncDeclaration()
	}
}

// PackageClause = "package" PackageName .
// PackageName   = identifier .
func (p *parser) packageClause() int32 {
	if p.tok().Kind != Package {
		p.fail(diag.Diagnostic{
			Code:    diag.MissingPackage,
			Message: "missing package clause",
			Primary: diag.Label{Span: p.tok().Span, Text: "expected `package` before this"},
			Notes:   []string{"every source file begins by naming its package"},
			Help:    []string{"for a program, make `package main` the first line of the file"},
		})
		p.syncDeclaration()
		return 0
	}
	keyword := p.tok()
	p.advance()
	if p.tok().Kind != Ident {
		p.nameExpected(keyword, "package", "package main")
		p.syncDeclaration()
		return 0
	}
	name := p.ident()
	if p.tok().Kind != Semicolon && p.tok().Kind != EOF {
		p.fail(p.expected("the end of the line", "the package clause ends after the package name"))
		p.syncDeclaration()
	}
	return name
}

// ImportDecl = "import" ( ImportSpec | "(" { ImportSpec ";" } ")" ) .
//
// The semicolon before the closing parenthesis may be left out.
func (p *parser) importDecl() (int32, bool) {
	keyword := p.tok()
	start := keyword.Span.Start
	p.advance()
	specs := []int32{}
	if p.tok().Kind != LeftParen {
		spec, ok := p.importSpec(keyword, false)
		if !ok {
			return 0, false
		}
		specs = append(specs, spec)
		if next := p.tok(); next.Kind == String || next.Kind == Comma {
			d := p.expected("the end of the line", "an `import` without parentheses names one package")
			d.Help = []string{"to import several packages, write a group: `import (`, one path a line, and `)`"}
			p.fail(d)
			return 0, false
		}
		return p.add(Node{Kind: NodeImportDecl, Span: p.span(start), A: p.addList(specs)}), true
	}
	open := p.tok()
	p.advance()
	p.parens++
	for p.tok().Kind != RightParen {
		if p.tok().Kind == Semicolon {
			p.advance()
			continue
		}
		if p.tok().Kind == EOF {
			p.fail(diag.Diagnostic{
				Code:    diag.UnexpectedToken,
				Message: "expected `)`, found end of file",
				Primary: diag.Label{Span: open.Span, Text: "this `(` has no matching `)`"},
				Help:    []string{"add `)` on a line of its own after the last import of the group"},
			})
			return 0, false
		}
		spec, ok := p.importSpec(keyword, true)
		if !ok {
			return 0, false
		}
		specs = append(specs, spec)
		tok := p.tok()
		if tok.Kind == Comma {
			d := p.expected("the end of the line", "the imports of a group are separated by line ends, not by commas")
			if p.peek().Kind == RightParen || p.file.LineOf(p.peek().Span.Start) != p.file.LineOf(tok.Span.Start) {
				d.Fixes = []diag.Fix{{Span: tok.Span, Replacement: "", Text: "remove the comma"}}
			} else {
				d.Help = []string{"write each import of the group on a line of its own"}
			}
			p.fail(d)
			return 0, false
		}
		if tok.Kind != Semicolon && tok.Kind != RightParen {
			p.fail(p.expected("the end of the line", "each import of a group stands on a line of its own"))
			return 0, false
		}
	}
	p.advance()
	p.parens--
	return p.add(Node{Kind: NodeImportDecl, Flag: FlagGrouped, Span: p.span(start), A: p.addList(specs)}), true
}

// ImportSpec = [ PackageName ] ImportPath .
// ImportPath = string_lit .
//
// The name `_` imports a package for its initialization only. A dot in place of the
// name is Go's form that comeback does not have: it is parsed, and refused where
// the imports are checked, with what to write.
func (p *parser) importSpec(keyword Token, grouped bool) (int32, bool) {
	tok := p.tok()
	start := tok.Span.Start
	name := int32(0)
	flag := uint32(0)
	example := "`import \"app/store\"`"
	switch {
	case tok.Kind == String:
	case tok.Kind == Ident && p.peek().Kind == String:
		name = p.ident()
	case tok.Kind == Period && p.peek().Kind == String:
		flag = FlagDot
		p.advance()
	case tok.Kind == Ident && (p.peek().Kind == Semicolon || p.peek().Kind == RightParen || p.peek().Kind == EOF):
		// `import fmt`: the path was written as a name.
		text := p.file.Slice(tok.Span)
		p.fail(diag.Diagnostic{
			Code:    diag.UnexpectedToken,
			Message: "expected the path of a package in double quotes, found identifier `" + text + "`",
			Primary: diag.Label{Span: tok.Span, Text: "an import names its package by a path, which is a string"},
			Fixes:   []diag.Fix{{Span: tok.Span, Replacement: "\"" + text + "\"", Text: "put the path in double quotes"}},
		})
		return 0, false
	case tok.Kind.IsKeyword() && p.peek().Kind == String:
		p.fail(diag.Diagnostic{
			Code:    diag.UnexpectedToken,
			Message: "`" + tok.Kind.String() + "` is a keyword and cannot be the name of an import",
			Primary: diag.Label{Span: tok.Span, Text: "expected a name for the package, or its path, here"},
			Help:    []string{"keywords are reserved words of the language; choose another name"},
		})
		return 0, false
	case tok.Kind == Rune:
		d := p.expected("the path of a package in double quotes", "a path is a string, and single quotes hold one character")
		d.Help = []string{"write the path in double quotes, as in " + example}
		p.fail(d)
		return 0, false
	case tok.Kind == Ident && (p.peek().Kind == Ident || p.peek().Kind == Period):
		// `import a b "p"` and `import a.b "p"`: more than a name before the path.
		p.advance()
		d := p.expected("the path of a package", "an import has one name before its path, as in `import st \"app/store\"`")
		d.Related = []diag.Label{{Span: tok.Span, Text: "the name of the import"}}
		p.fail(d)
		return 0, false
	case grouped:
		p.fail(p.expected("the path of a package", "each line of the group imports a package, as in `\"app/store\"`"))
		return 0, false
	default:
		d := p.expected("the path of a package", "`import` is followed by the path of the package, as in "+example)
		if tok.Kind == Semicolon || tok.Kind == EOF || p.file.LineOf(tok.Span.Start) != p.file.LineOf(keyword.Span.Start) {
			d.Primary = diag.Label{Span: keyword.Span, Text: "this `import` names no package"}
			d.Message = "expected the path of a package after `import`"
			d.Help = []string{"write the path in double quotes on the same line, as in " + example}
		}
		p.fail(d)
		return 0, false
	}
	at := p.tok()
	p.advance()
	path := p.add(Node{Kind: NodeString, Span: at.Span})
	if text := p.file.Slice(at.Span); len(text) > 4 && text[len(text)-3:len(text)-1] == ".h" {
		p.readsC = true
	}
	return p.add(Node{Kind: NodeImportSpec, Flag: flag, Span: p.span(start), A: name, B: path}), true
}
