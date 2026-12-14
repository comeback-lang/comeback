package syntax

import (
	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/source"
)

// isMode reports whether a token is one of the parameter modes, `inout` or `sink`.
func (p *parser) isMode(tok Token) bool {
	return p.isWord(tok, "inout") || p.isWord(tok, "sink")
}

// mode consumes a mode and returns its flags: `inout`, `inout var` or `sink`. `var`
// after `sink` is reported and left where it is: the caller gives up when it finds it.
func (p *parser) mode() uint16 {
	flag := FlagInout
	if p.isWord(p.tok(), "sink") {
		flag = FlagSink
	}
	p.mark(ClassOwnership)
	p.advance()
	if p.tok().Kind != Var {
		return flag
	}
	word := p.tok()
	if flag == FlagSink {
		p.fail(diag.Diagnostic{
			Code:    diag.UnexpectedToken,
			Message: "`var` goes with `inout`, not with `sink`",
			Primary: diag.Label{Span: word.Span, Text: "what is given by `sink` is owned already"},
			Notes:   []string{"`inout var` lends a slice as the variable that owns it, so that the function can grow it; `sink` hands the slice over, and its new owner can grow it without the word"},
			Fixes:   []diag.Fix{{Span: source.Span{Start: word.Span.Start, End: p.peek().Span.Start}, Replacement: "", Text: "remove `var`"}},
		})
		return flag
	}
	p.advance()
	return flag | FlagVar
}

// varAlone reports `var` where a mode would stand, with no `inout` before it.
func (p *parser) varAlone() {
	word := p.tok()
	p.fail(diag.Diagnostic{
		Code:    diag.UnexpectedToken,
		Message: "`var` stands after the mode `inout`, as in `dst inout var []byte`",
		Primary: diag.Label{Span: word.Span, Text: "no mode before this"},
		Notes:   []string{"`inout var` lends a slice as the variable that owns it: the function may grow it, cut it short and assign it; `var` alone is no mode"},
		Fixes:   []diag.Fix{{Span: source.Span{Start: word.Span.Start, End: word.Span.Start}, Replacement: "inout ", Text: "write `inout var`"}},
	})
}

// lowerFirst returns a name with its first letter in lower case, for a message that
// suggests the name of a field or a variable.
func lowerFirst(name string) string {
	if name == "" || name[0] < 'A' || name[0] > 'Z' {
		return name
	}
	return string(name[0]+'a'-'A') + name[1:]
}

// ---- Constants, variables and types

// Declaration = ConstDecl | TypeDecl | VarDecl .
// ConstDecl   = "const" ( ConstSpec | "(" { ConstSpec ";" } ")" ) .
// TypeDecl    = "type" ( TypeSpec | "(" { TypeSpec ";" } ")" ) .
// VarDecl     = "var" ( VarSpec | "(" { VarSpec ";" } ")" ) .
//
// The semicolon before the closing parenthesis may be left out.
func (p *parser) declaration() (int32, bool) {
	keyword := p.tok()
	start := keyword.Span.Start
	p.advance()
	kind := NodeConstDecl
	what := "constant"
	switch keyword.Kind {
	case Var:
		kind = NodeVarDecl
		what = "variable"
	case Type:
		kind = NodeTypeDecl
		what = "type"
	}
	specs := []int32{}
	flag := uint16(0)
	if p.tok().Kind != LeftParen {
		spec, ok := p.spec(keyword, false)
		if !ok {
			return 0, false
		}
		specs = append(specs, spec)
		return p.add(Node{Kind: kind, Span: p.span(start), A: p.addList(specs)}), true
	}
	open := p.tok()
	flag = FlagGrouped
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
				Help:    []string{"add `)` on a line of its own after the last " + what + " of the group"},
			})
			return 0, false
		}
		spec, ok := p.spec(keyword, true)
		if !ok {
			return 0, false
		}
		specs = append(specs, spec)
		if k := p.tok().Kind; k != Semicolon && k != RightParen {
			p.fail(p.expected("the end of the line", "each "+what+" of a group is declared on a line of its own"))
			return 0, false
		}
	}
	p.advance()
	p.parens--
	return p.add(Node{Kind: kind, Flag: flag, Span: p.span(start), A: p.addList(specs)}), true
}

func (p *parser) spec(keyword Token, grouped bool) (int32, bool) {
	switch keyword.Kind {
	case Var:
		return p.varSpec(keyword, grouped)
	case Type:
		return p.typeSpec(keyword, grouped)
	}
	return p.constSpec(keyword, grouped)
}

// declared checks that the name of a declaration stands at the current token.
func (p *parser) declared(keyword Token, grouped bool, what string, example string) bool {
	tok := p.tok()
	if tok.Kind == Ident {
		return true
	}
	if !grouped {
		p.nameExpected(keyword, what, example)
		return false
	}
	if tok.Kind.IsKeyword() {
		p.fail(diag.Diagnostic{
			Code:    diag.UnexpectedToken,
			Message: "`" + tok.Kind.String() + "` is a keyword and cannot be the name of a " + what,
			Primary: diag.Label{Span: tok.Span, Text: "expected the name of a " + what + " here"},
			Help:    []string{"keywords are reserved words of the language; choose another name"},
		})
		return false
	}
	p.fail(p.expected("a "+what+" name", "each line of the group declares a "+what+", as in `"+example+"`"))
	return false
}

// IdentifierList = identifier { "," identifier } .
func (p *parser) identifierList(what string) ([]int32, bool) {
	names := []int32{p.ident()}
	for p.tok().Kind == Comma {
		p.advance()
		if p.tok().Kind != Ident {
			p.fail(p.expected("a "+what+" name", "a name must follow the `,`"))
			return names, false
		}
		names = append(names, p.ident())
	}
	return names, true
}

// ExpressionList = Expression { "," Expression } .
func (p *parser) expressionList(what string) ([]int32, bool) {
	list := []int32{}
	for {
		expr, ok := p.expression(what)
		if !ok {
			return list, false
		}
		list = append(list, expr)
		if p.tok().Kind != Comma {
			return list, true
		}
		comma := p.tok()
		p.advance()
		if !p.valueAfter(comma) {
			return list, false
		}
		what = "an expression"
	}
}

// defineInDeclaration reports `:=` where a declaration wants `=`.
func (p *parser) defineInDeclaration(keyword Token) {
	word := "`" + keyword.Kind.String() + "`"
	p.fail(diag.Diagnostic{
		Code:    diag.UnexpectedToken,
		Message: "a " + word + " declaration gives its value with `=`, not `:=`",
		Primary: diag.Label{Span: p.tok().Span, Text: "expected `=`"},
		Related: []diag.Label{{Span: keyword.Span, Text: word + " already declares the name"}},
		Fixes:   []diag.Fix{{Span: p.tok().Span, Replacement: "=", Text: "write `=`"}},
	})
}

// ConstSpec = IdentifierList [ [ Type ] "=" ExpressionList ] .
func (p *parser) constSpec(keyword Token, grouped bool) (int32, bool) {
	if !p.declared(keyword, grouped, "constant", "const limit = 10") {
		return 0, false
	}
	start := p.tok().Span.Start
	names, ok := p.identifierList("constant")
	if !ok {
		return 0, false
	}
	typ := int32(0)
	if k := p.tok().Kind; k != Assign && k != Define && k != Semicolon && k != RightParen && k != EOF {
		typ, ok = p.parseType()
		if !ok {
			return 0, false
		}
	}
	values := []int32{}
	switch p.tok().Kind {
	case Define:
		p.defineInDeclaration(keyword)
		return 0, false
	case Assign:
		op := p.tok()
		p.advance()
		if !p.valueAfter(op) {
			return 0, false
		}
		values, ok = p.expressionList("a value")
		if !ok {
			return 0, false
		}
	}
	return p.add(Node{Kind: NodeConstSpec, Span: p.span(start), A: p.addList(names), B: typ, C: p.addList(values)}), true
}

// VarSpec = IdentifierList ( Type [ "=" ExpressionList ] | "=" ExpressionList ) .
func (p *parser) varSpec(keyword Token, grouped bool) (int32, bool) {
	if !p.declared(keyword, grouped, "variable", "var count int") {
		return 0, false
	}
	start := p.tok().Span.Start
	names, ok := p.identifierList("variable")
	if !ok {
		return 0, false
	}
	typ := int32(0)
	switch k := p.tok().Kind; {
	case k == Define:
		p.defineInDeclaration(keyword)
		return 0, false
	case k == Semicolon || k == RightParen || k == EOF:
		last := p.tree.Nodes[names[len(names)-1]]
		name := p.tree.Names.Name(last.Name)
		p.fail(diag.Diagnostic{
			Code:    diag.UnexpectedToken,
			Message: "variable `" + name + "` has neither a type nor a value",
			Primary: diag.Label{Span: last.Span, Text: "expected a type or `=` after this"},
			Help:    []string{"give it a type, as in `var " + name + " int`, or a value, as in `var " + name + " = 0`"},
		})
		return 0, false
	case k != Assign && k != Not && !p.startsType(p.tok()):
		d := p.expected("a type or `=`", "the type of the variable goes here, or `=` and its value")
		if k == Int || k == Float || k == Rune || k == String {
			at := p.tok().Span.Start
			d.Fixes = []diag.Fix{{Span: source.Span{Start: at, End: at}, Replacement: "= ", Text: "give the value with `=`"}}
		}
		p.fail(d)
		return 0, false
	case k != Assign:
		typ, ok = p.parseType()
		if !ok {
			return 0, false
		}
	}
	values := []int32{}
	switch p.tok().Kind {
	case Define:
		p.defineInDeclaration(keyword)
		return 0, false
	case Assign:
		op := p.tok()
		p.advance()
		if !p.valueAfter(op) {
			return 0, false
		}
		values, ok = p.expressionList("a value")
		if !ok {
			return 0, false
		}
	}
	return p.add(Node{Kind: NodeVarSpec, Span: p.span(start), A: p.addList(names), B: typ, C: p.addList(values)}), true
}

// startsTypeParameters reports whether the `[` at the current token opens a list of type
// parameters, as in `type List[T any]`, and not an array or slice type, as in
// `type Row [N]int`.
func (p *parser) startsTypeParameters() bool {
	if p.tok().Kind != LeftBracket || p.peek().Kind != Ident {
		return false
	}
	switch p.peekAt(2).Kind {
	case Ident, Comma, Interface, Tilde, Mul, LeftBracket, Map, Func, Chan, Struct:
		return true
	}
	return false
}

// startsEnum reports whether the current token starts a closed enum: `enum` followed by
// its block, or by the name of its underlying type and then the block, as in
// `type State enum {` and `type Opcode enum uint8 {`. `enum` is a keyword only there; in
// `type T enum` it is the name of a type, as in Go. Neither form is valid Go.
func (p *parser) startsEnum() bool {
	if !p.isWord(p.tok(), "enum") {
		return false
	}
	switch {
	case p.peek().Kind == LeftBrace:
		return true
	case p.peek().Kind == Ident && p.peekAt(2).Kind == LeftBrace:
		return true
	case p.peek().Kind == Ident && p.peekAt(2).Kind == Period && p.peekAt(3).Kind == Ident && p.peekAt(4).Kind == LeftBrace:
		return true
	}
	return false
}

// closedEnum reports a closed enum, which this version of cb reads but does not compile
// yet, over `enum` and its underlying type. The help gives Go's form of the same type,
// which compiles, and says what it does not check.
func (p *parser) closedEnum(name int32) {
	p.mark(ClassKeyword)
	keyword := p.tok()
	end := keyword.Span.End
	for n := 1; p.peekAt(n).Kind != LeftBrace; n++ {
		end = p.peekAt(n).Span.End
	}
	underlying := "int"
	if end > keyword.Span.End {
		underlying = p.file.Slice(source.Span{Start: p.peek().Span.Start, End: end})
	}
	p.unsupportedWithHelp(source.Span{Start: keyword.Span.Start, End: end}, "closed enums", []string{
		"until then, Go's form compiles: `type " + p.tree.Name(name) + " " + underlying + "` with a `const` block and `iota`; " +
			"it is open, so nothing checks that a value is a member or that a switch names every member",
	})
}

// TypeSpec = identifier [ "=" ] Type .
func (p *parser) typeSpec(keyword Token, grouped bool) (int32, bool) {
	if !p.declared(keyword, grouped, "type", "type Celsius float64") {
		return 0, false
	}
	start := p.tok().Span.Start
	name := p.ident()
	flag := uint16(0)
	if p.startsTypeParameters() {
		p.unsupportedWithHelp(p.group(), "type parameters", []string{"declare the type for the concrete types it is used with"})
		return 0, false
	}
	if p.tok().Kind == Assign {
		flag = FlagAlias
		p.advance()
	}
	if p.isWord(p.tok(), "view") && p.peek().Kind == Struct {
		p.mark(ClassOwnership)
		p.unsupported(source.Span{Start: p.tok().Span.Start, End: p.peek().Span.End}, "`view struct` types")
		return 0, false
	}
	if flag == 0 && p.startsEnum() {
		p.closedEnum(name)
		return 0, false
	}
	if k := p.tok().Kind; k == Semicolon || k == RightParen || k == EOF {
		text := p.tree.Name(name)
		p.fail(diag.Diagnostic{
			Code:    diag.UnexpectedToken,
			Message: "type `" + text + "` is declared without a type to stand for",
			Primary: diag.Label{Span: p.tree.Nodes[name].Span, Text: "expected a type after this"},
			Help:    []string{"say what the new type is made of, as in `type " + text + " struct { ... }` or `type " + text + " int`"},
		})
		return 0, false
	}
	typ, ok := p.parseType()
	if !ok {
		return 0, false
	}
	return p.add(Node{Kind: NodeTypeSpec, Flag: flag, Span: p.span(start), A: name, B: typ}), true
}

// ---- Functions and methods

// FunctionDecl = "func" identifier Signature Block .
// MethodDecl   = "func" Receiver identifier Signature Block .
func (p *parser) funcDecl() (int32, bool) {
	keyword := p.tok()
	start := keyword.Span.Start
	p.advance()
	receiver := int32(0)
	what := "function"
	example := "func main() {}"
	after := keyword
	if p.tok().Kind == LeftParen {
		r, ok := p.receiver()
		if !ok {
			return 0, false
		}
		receiver = r
		what = "method"
		example = "func (c Counter) Value() int { ... }"
		after = p.toks[p.pos-1]
	}
	if p.tok().Kind != Ident {
		p.nameExpected(after, what, example)
		return 0, false
	}
	name := p.ident()
	if p.tok().Kind == LeftBracket {
		p.unsupportedWithHelp(p.group(), "type parameters", []string{"write the " + what + " for the concrete types it is used with"})
		return 0, false
	}
	if p.tok().Kind != LeftParen {
		p.fail(p.expected("`(`", "a "+what+" name is followed by its parameter list"))
		return 0, false
	}
	signature, single, ok := p.signature()
	if !ok {
		return 0, false
	}
	signatureEnd := p.previousEnd(start)
	if !p.openBrace(start, "a function body", "the signature", "declaration") {
		tok := p.tok()
		switch {
		case p.quiet:
		case tok.Kind == Semicolon || tok.Kind == EOF:
			p.fail(diag.Diagnostic{
				Code:    diag.UnexpectedToken,
				Message: what + " `" + p.tree.Name(name) + "` has no body",
				Primary: diag.Label{Span: source.Span{Start: start, End: signatureEnd}, Text: "expected `{` after this"},
				Help:    []string{"a " + what + " needs a body, even an empty one: `" + p.file.Slice(source.Span{Start: start, End: signatureEnd}) + " {}`"},
			})
		default:
			d := p.expected("`{`", "the body of the "+what+" must start here")
			if single && p.startsType(tok) {
				d.Help = []string{"to return several values, put their types in parentheses, as in `(int, string)`"}
			}
			p.fail(d)
		}
		return 0, false
	}
	body := p.block()
	return p.add(Node{Kind: NodeFuncDecl, Span: p.span(start), A: name, B: signature, C: body, D: receiver}), true
}

// Receiver = "(" [ identifier [ Mode ] ] Type ")" .
// Mode     = "inout" [ "var" ] | "sink" .
func (p *parser) receiver() (int32, bool) {
	open := p.tok()
	start := open.Span.Start
	p.advance()
	p.parens++
	if p.tok().Kind == RightParen {
		d := p.expected("a receiver", "the type this method belongs to goes here")
		d.Help = []string{"a receiver is a name and a type, as in `func (c Counter) Value() int`; a function has no parentheses before its name"}
		p.fail(d)
		return 0, false
	}
	name := int32(0)
	flag := uint16(0)
	// A name comes first unless the receiver is a type alone: `(T)`, `(pkg.T)` or
	// `(T[A])`. In `(s []int)` the bracket starts a slice type, not type arguments.
	if next := p.peek().Kind; p.tok().Kind == Ident && next != RightParen && next != Period && (next != LeftBracket || p.peekAt(2).Kind == RightBracket) {
		name = p.ident()
		if p.isMode(p.tok()) && p.peek().Kind != RightParen {
			flag = p.mode()
		}
		if p.tok().Kind == Var {
			if flag == 0 {
				p.varAlone()
			}
			return 0, false
		}
	}
	if p.tok().Kind == Mul {
		p.pointerReceiver(name, flag)
		return 0, false
	}
	typ, ok := p.parseType()
	if !ok {
		return 0, false
	}
	if p.tok().Kind == Comma {
		p.fail(diag.Diagnostic{
			Code:    diag.UnexpectedToken,
			Message: "a method has exactly one receiver",
			Primary: diag.Label{Span: p.tok().Span, Text: "expected `)` here"},
			Help:    []string{"the other values are parameters: they go in the list after the method's name"},
		})
		return 0, false
	}
	if p.tok().Kind != RightParen {
		d := p.expected("`)`", "the receiver is still open here")
		d.Related = []diag.Label{{Span: open.Span, Text: "the receiver starts here"}}
		p.fail(d)
		p.abandon(open)
		return 0, false
	}
	p.advance()
	p.parens--
	return p.add(Node{Kind: NodeReceiver, Flag: flag, Span: p.span(start), A: name, B: typ}), true
}

// pointerReceiver reports Go's `(c *Counter)`. comeback writes `(c inout Counter)`.
func (p *parser) pointerReceiver(name int32, flag uint16) {
	star := p.tok()
	d := diag.Diagnostic{
		Code:    diag.PointerReceiver,
		Message: "a method cannot have a pointer receiver",
		Primary: diag.Label{Span: star.Span, Text: "a receiver is never a pointer"},
		Notes:   []string{"a method that changes its receiver declares it `inout`, and the change is made to the caller's value"},
	}
	typeName := "T"
	if p.peek().Kind == Ident {
		typeName = p.file.Slice(p.peek().Span)
	}
	switch {
	case name != 0 && flag == 0:
		d.Fixes = []diag.Fix{{Span: star.Span, Replacement: "inout ", Text: "declare the receiver `inout`"}}
	case name != 0:
		d.Fixes = []diag.Fix{{Span: star.Span, Replacement: "", Text: "remove the `*`"}}
	default:
		d.Help = []string{"name the receiver and declare it `inout`, as in `(x inout " + typeName + ")`"}
	}
	p.fail(d)
}

// Signature = Parameters [ Result ] [ "!" PlainType ] .
// Result    = Parameters | PlainType .
//
// The type after `!` is the error the function may return in place of its results.
// The second result says whether the signature has one result written without
// parentheses.
func (p *parser) signature() (int32, bool, bool) {
	start := p.tok().Span.Start
	params, ok := p.parameters("parameter")
	if !ok {
		return 0, false, false
	}
	results := []int32{}
	single := false
	switch tok := p.tok(); {
	case tok.Kind == LeftParen:
		results, ok = p.parameters("result")
		if !ok {
			return 0, false, false
		}
		if mark := p.tok(); mark.Kind == Question {
			// `func f() (int ! E)?`: the parentheses were read as the list of results.
			whole := source.Span{Start: tok.Span.Start, End: mark.Span.End}
			p.fail(diag.Diagnostic{
				Code:    diag.UnexpectedToken,
				Message: "`?` cannot follow the list of results",
				Primary: diag.Label{Span: mark.Span, Text: "this `?` has no type on its left"},
				Related: []diag.Label{{Span: source.Span{Start: tok.Span.Start, End: mark.Span.Start}, Text: "the parentheses after the parameters hold the results of the function"}},
				Notes:   []string{"after the parameters, `(` opens the list of results; a type that itself starts with `(` stands inside that list"},
				Fixes:   []diag.Fix{{Span: whole, Replacement: "(" + p.file.Slice(whole) + ")", Text: "for one optional result, put the whole type in parentheses"}},
			})
			return 0, false, false
		}
	case p.isWord(tok, "from") && p.peek().Kind != LeftBrace:
	case p.isMode(tok) && (p.peek().Kind == Var || p.peek().Kind != LeftBrace && p.startsType(p.peek())):
		// `func f() inout []int`: a mode before the type of the one result.
		p.resultMode()
		return 0, false, false
	case p.startsType(tok):
		typ, ok := p.plainType()
		if !ok {
			return 0, false, false
		}
		single = true
		results = append(results, p.add(Node{Kind: NodeParam, Span: p.tree.Nodes[typ].Span, A: p.addList([]int32{}), B: typ}))
	}
	failure := int32(0)
	if p.tok().Kind == Not {
		f, ok := p.errorType()
		if !ok {
			return 0, false, false
		}
		failure = f
		single = false
	}
	if p.isWord(p.tok(), "from") && p.peek().Kind != LeftBrace {
		p.mark(ClassOwnership)
		p.unsupported(p.through(), "`from` clauses")
		return 0, false, false
	}
	return p.add(Node{Kind: NodeSignature, Span: p.span(start), A: p.addList(params), B: p.addList(results), C: failure}), single, true
}

// resultMode reports a mode written on a result. The parser stands at the mode.
func (p *parser) resultMode() {
	word := p.tok()
	p.mark(ClassOwnership)
	mode := p.file.Slice(word.Span)
	after := p.peek().Span.Start
	if p.peek().Kind == Var {
		mode, after = mode+" var", p.peekAt(2).Span.Start
	}
	p.fail(diag.Diagnostic{
		Code:    diag.UnexpectedToken,
		Message: "a result cannot be `" + mode + "`",
		Primary: diag.Label{Span: word.Span, Text: "a mode stands only on a parameter or a receiver"},
		Notes:   []string{"a mode says how the caller hands a value to the function; a result goes the other way, and the caller always owns it"},
		Fixes:   []diag.Fix{{Span: source.Span{Start: word.Span.Start, End: after}, Replacement: "", Text: "remove `" + mode + "`"}},
	})
}

// Parameters    = "(" [ ParameterList [ "," ] ] ")" .
// ParameterList = ParameterDecl { "," ParameterDecl } .
// ParameterDecl = [ IdentifierList [ Mode ] ] [ "..." ] Type .
//
// As in Go, either every parameter has a name or none has. A mode follows the names it
// applies to, so a parameter that has a mode has a name, which may be `_`: in
// `(sink Writer)` the word `sink` is the name of the parameter, as it is in Go. what is
// "parameter" or "result".
func (p *parser) parameters(what string) ([]int32, bool) {
	type entry struct {
		name int32 // 0 when the entry is a type alone, or a name that waits for its type
		typ  int32
		flag uint16 // FlagVariadic, FlagInout or FlagSink, and FlagVar
	}
	open := p.tok()
	p.advance()
	p.parens++
	entries := []entry{}
	for p.tok().Kind != RightParen {
		if k := p.tok().Kind; k == LeftBrace || k == Semicolon || k == EOF {
			d := p.expected("`)`", "the "+what+" list is still open here")
			d.Related = []diag.Label{{Span: open.Span, Text: "the " + what + " list starts here"}}
			p.fail(d)
			p.abandon(open)
			return []int32{}, false
		}
		e := entry{}
		if p.tok().Kind == Ident && p.peek().Kind == Var && what == "parameter" {
			p.advance()
			p.varAlone()
			return []int32{}, false
		}
		if p.tok().Kind == Ident && (p.startsType(p.peek()) || p.peek().Kind == Ellipsis) {
			e.name = p.ident()
			if p.isMode(p.tok()) && (p.startsType(p.peek()) || p.peek().Kind == Ellipsis || p.peek().Kind == Var) {
				if what == "result" {
					p.resultMode()
					return []int32{}, false
				}
				e.flag = p.mode()
				if p.tok().Kind == Var {
					return []int32{}, false // `sink var`, reported by mode
				}
			}
		}
		if p.tok().Kind == Ellipsis {
			e.flag |= FlagVariadic
			p.advance()
		}
		typ, ok := p.parseType()
		if !ok {
			return []int32{}, false
		}
		e.typ = typ
		entries = append(entries, e)
		if !p.separator(open, what+" list", what, RightParen) {
			return []int32{}, false
		}
	}
	p.advance()
	p.parens--

	named := int32(0)
	for _, e := range entries {
		if e.name != 0 && named == 0 {
			named = e.name
		}
	}
	list := []int32{}
	if named == 0 {
		for _, e := range entries {
			list = append(list, p.add(Node{Kind: NodeParam, Flag: e.flag, Span: p.tree.Nodes[e.typ].Span, A: p.addList([]int32{}), B: e.typ}))
		}
		return list, true
	}
	waiting := []int32{}
	for _, e := range entries {
		if e.name == 0 {
			if p.tree.Nodes[e.typ].Kind != NodeIdent || e.flag != 0 {
				p.mixedParameters(what, e.typ, named)
				return []int32{}, false
			}
			waiting = append(waiting, e.typ)
			continue
		}
		waiting = append(waiting, e.name)
		span := source.Span{Start: p.start(waiting[0]), End: p.tree.Nodes[e.typ].Span.End}
		list = append(list, p.add(Node{Kind: NodeParam, Flag: e.flag, Span: span, A: p.addList(waiting), B: e.typ}))
		waiting = []int32{}
	}
	if len(waiting) > 0 {
		p.mixedParameters(what, waiting[0], named)
		return []int32{}, false
	}
	return list, true
}

// mixedParameters reports a list where some parameters have names and others do not.
// The list is already parsed, so the message is added whatever the token at hand is.
func (p *parser) mixedParameters(what string, bare int32, named int32) {
	p.tree.Broken = true
	if p.quiet {
		return
	}
	p.quiet = true
	d := diag.Diagnostic{
		Code:    diag.UnexpectedToken,
		Message: "a " + what + " list cannot mix " + what + "s that have names with " + what + "s that have none",
		Primary: diag.Label{Span: p.tree.Nodes[bare].Span, Text: "this is a name without a type, or a type without a name"},
		Related: []diag.Label{{Span: p.tree.Nodes[named].Span, Text: "this " + what + " has a name"}},
		Help:    []string{"give every " + what + " a name and a type, as in `(a int, b string)`, or only types, as in `(int, string)`"},
	}
	if n := p.tree.Nodes[bare]; n.Kind == NodeResultType && n.A != 0 && p.tree.Nodes[n.A].Kind == NodeIdent {
		// `e ! E` is one type, a value of type `e` or an error. The other reading, a
		// name and the type `! E`, takes parentheses.
		name := p.file.Slice(p.tree.Nodes[n.A].Span)
		rest := source.Span{Start: p.tree.Nodes[n.A].Span.End, End: n.Span.End}
		for rest.Start < rest.End && p.file.Text[rest.Start] == ' ' {
			rest.Start++
		}
		d.Primary.Text = "this is one type: a value of type `" + name + "`, or an error"
		d.Help = []string{"a name followed by `!` is read as the value type of a result type"}
		d.Fixes = []diag.Fix{{
			Span:        rest,
			Replacement: "(" + p.file.Slice(rest) + ")",
			Text:        "for a " + what + " named `" + name + "` that holds only an error, put its type in parentheses",
		}}
	}
	p.diags = append(p.diags, d)
}
