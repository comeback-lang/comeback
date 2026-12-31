package syntax

import (
	"strings"

	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/source"
)

// isMode reports whether a token is one of the parameter modes, `inout` or `sink`.
func (p *parser) isMode(tok Token) bool {
	return p.isWord(tok, "inout") || p.isWord(tok, "sink")
}

// mode consumes a mode and returns its flags: `inout`, `inout var` or `sink`. `var`
// after `sink` is reported and left where it is: the caller gives up when it finds it.
func (p *parser) mode() uint32 {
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

// modeFirst reports a mode that is written before the name of its parameter, as in
// `inout var p []byte`. The mode begins at a token and has a number of words. The answer
// is false where what follows them is no name with a type behind it.
func (p *parser) modeFirst(at int, words int) bool {
	if at+words+1 >= len(p.toks) {
		return false
	}
	first, last, name, end := p.toks[at], p.toks[at+words-1], p.toks[at+words], at+words
	if words > 1 {
		// No parameter begins with `inout var`, so what follows is read as names also
		// where there are several: `inout var a, b []int`.
		for end+2 < len(p.toks) && p.toks[end].Kind == Ident && p.toks[end+1].Kind == Comma && p.toks[end+2].Kind == Ident {
			end += 2
		}
	}
	after := p.toks[end+1]
	if !p.isMode(first) || name.Kind != Ident || p.isMode(name) || !p.startsType(after) && after.Kind != Ellipsis {
		return false
	}
	if after.Kind == Func && p.funcWord(name) != 0 {
		return false // the type `mutating func(...)` or `once func(...)`
	}
	if after.Kind == LeftBracket {
		// `Box[int]` alone is a type with its type arguments, as in parameters.
		if to := p.closing(end + 1); to >= 0 && to+1 < len(p.toks) && !p.startsType(p.toks[to+1]) {
			return false
		}
	}
	names := source.Span{Start: name.Span.Start, End: p.toks[end].Span.End}
	mode, noun, each := p.file.Text[first.Span.Start:last.Span.End], "name", []string{}
	for i := at + words; i <= end; i += 2 {
		each = append(each, p.file.Slice(p.toks[i].Span))
	}
	if len(each) > 1 {
		noun = "names"
	}
	meant, does := mode, "write the mode after the "+noun
	if words > 1 && p.isWord(first, "sink") {
		meant, does = "sink", does+", and leave `var` out: what is given by `sink` is owned already"
	}
	p.fail(diag.Diagnostic{
		Code:    diag.ModeAsName,
		Message: "`" + mode + "` stands before the " + noun + " `" + strings.Join(each, ", ") + "`, and a mode stands after the " + noun + " it applies to",
		Primary: diag.Label{Span: source.Span{Start: first.Span.Start, End: last.Span.End}, Text: "read as the name of a parameter here"},
		Notes:   []string{"a mode follows the name of its parameter, as in `dst inout []byte`, so that a parameter that Go code names `inout` or `sink` keeps its meaning"},
		Fixes:   []diag.Fix{{Span: source.Span{Start: first.Span.Start, End: names.End}, Replacement: p.file.Slice(names) + " " + meant, Text: does}},
	})
	return true
}

// sharedFirst reports `shared c Config` in a list of parameters, where the word stands before the
// name in place of before the type. The answer is false for every list that can be read.
func (p *parser) sharedFirst() bool {
	if p.pos+2 >= len(p.toks) {
		return false
	}
	word, name, after := p.toks[p.pos], p.toks[p.pos+1], p.toks[p.pos+2]
	if !p.isWord(word, "shared") || name.Kind != Ident || p.isWord(name, "shared") || p.isMode(name) || !p.startsType(after) || after.Kind == Func && p.funcWord(name) != 0 {
		return false
	}
	if after.Kind == LeftBracket {
		// `shared Box[int]` is a type with its type arguments, or a parameter of one.
		if to := p.closing(p.pos + 2); to < 0 || to+1 >= len(p.toks) || !p.startsType(p.toks[to+1]) {
			return false
		}
	}
	p.fail(diag.Diagnostic{
		Code:    diag.UnexpectedToken,
		Message: "`shared` stands before the name `" + p.file.Slice(name.Span) + "`, and it is a part of the type",
		Primary: diag.Label{Span: word.Span, Text: "read as the name of a parameter here"},
		Notes:   []string{"`shared` makes a type of the one behind it, as `*` does: `c shared Config` is a parameter `c` of the type `shared Config`"},
		Fixes:   []diag.Fix{{Span: source.Span{Start: word.Span.Start, End: name.Span.End}, Replacement: p.file.Slice(name.Span) + " shared", Text: "write the word after the name"}},
	})
	return true
}

// sharedMode reports `c shared inout Config` in a list of parameters, where the mode stands behind
// a word that is a part of the type.
func (p *parser) sharedMode() bool {
	if p.pos+3 >= len(p.toks) || p.tok().Kind != Ident || !p.isWord(p.toks[p.pos+1], "shared") || !p.isMode(p.toks[p.pos+2]) || !p.startsType(p.toks[p.pos+3]) {
		return false
	}
	word, mode := p.toks[p.pos+1], p.toks[p.pos+2]
	both := source.Span{Start: word.Span.Start, End: mode.Span.End}
	p.fail(diag.Diagnostic{
		Code:    diag.UnexpectedToken,
		Message: "the mode `" + p.file.Slice(mode.Span) + "` stands behind `shared`, which is a part of the type",
		Primary: diag.Label{Span: both, Text: "the mode comes first, and then the type"},
		Notes:   []string{"a mode follows the name of its parameter, and the type stands behind the mode: `c inout shared Config` lends a variable of the type `shared Config`"},
		Fixes:   []diag.Fix{{Span: both, Replacement: p.file.Slice(mode.Span) + " shared", Text: "write the mode in front of the type"}},
	})
	return true
}

// varAlone reports `var` where a mode would stand, with no `inout` before it.
func (p *parser) varAlone() {
	word := p.tok()
	if p.modeFirst(p.pos-1, 2) {
		return
	}
	if before := p.toks[p.pos-1]; p.isWord(before, "inout") {
		// `func(inout var []int)`: a mode follows a name, so `inout` is the name here.
		p.fail(diag.Diagnostic{
			Code:    diag.ModeAsName,
			Message: "`inout` is the name of this parameter, not its mode",
			Primary: diag.Label{Span: before.Span, Text: "read as a name: a mode follows the name it applies to"},
			Related: []diag.Label{{Span: word.Span, Text: "`var` stands after the mode `inout`, and there is none before it"}},
			Notes:   []string{"a mode stands after the name of its parameter, as in `dst inout var []byte`, so that a parameter that Go code names `inout` keeps its meaning"},
			Fixes:   []diag.Fix{{Span: source.Span{Start: before.Span.Start, End: before.Span.Start}, Replacement: "_ ", Text: "name the parameter `_`, and `inout var` is its mode"}},
			Help:    []string{"where the function uses the parameter, give it a name of its own in place of `_`"},
		})
		return
	}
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
	flag := uint32(0)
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
//
// The two are told apart as Go's compiler tells them apart. `[P C` with two names, or
// with something after the name that no expression goes on with, is a list of type
// parameters, and so is `[P [`. `[P *C]` and `[P (C)]` are the lengths of arrays, a
// product and a call, unless a comma follows inside the brackets or a term of what
// follows is written as only a type is: `type T[P *C, Q any]`, `type T[P *[]int]`,
// `type T[P *C | ~int]`. A composite literal is no such term, so `[len([3]int{})]byte`
// is an array.
func (p *parser) startsTypeParameters() bool {
	if p.tok().Kind != LeftBracket || p.peek().Kind != Ident {
		return false
	}
	switch p.peekAt(2).Kind {
	case Ident, Comma, Interface, Tilde, Map, Func, Chan, Arrow, Struct, LeftBracket:
		return true
	case Mul, LeftParen:
		end := p.closing(p.pos)
		if end < 0 {
			return false
		}
		depth := 0
		for i := p.pos; i < end; i++ {
			switch p.toks[i].Kind {
			case LeftParen, LeftBracket, LeftBrace:
				depth++
			case RightParen, RightBracket, RightBrace:
				depth--
			case Comma:
				if depth == 1 {
					return true
				}
			}
		}
		if p.peekAt(2).Kind == Mul {
			return p.typeTermIn(p.pos+3, end)
		}
		inner := p.closing(p.pos + 2)
		if inner < 0 || inner > end {
			return false
		}
		if p.typeTermIn(p.pos+3, inner) {
			return true
		}
		return p.toks[inner+1].Kind == Or && p.typeTermIn(inner+2, end)
	}
	return false
}

// nameWithType reports whether an entry of a list of parameters that has a name and a type
// starts at the current token.
func (p *parser) nameWithType() bool {
	if p.tok().Kind != Ident || !p.startsType(p.peek()) && p.peek().Kind != Ellipsis {
		return false
	}
	if p.peek().Kind != LeftBracket {
		return true
	}
	// `Box[int]` alone is a type with its type arguments; `xs []int` and `a [4]int` are a
	// name and its type. What tells them apart is what follows the brackets: the element
	// type of a slice or an array.
	end := p.closing(p.pos + 1)
	return end < 0 || end+1 >= len(p.toks) || p.startsType(p.toks[end+1])
}

// clauseAt reports whether a `from` clause starts at token i: the word, and what it names. `from`
// is the name of a type as well, and no name follows a type in a list.
func (p *parser) clauseAt(i int) bool {
	if i >= len(p.toks) || !p.isWord(p.toks[i], "from") {
		return false
	}
	switch p.kindAt(i + 1) {
	case Ident, And, LeftParen:
		return true
	}
	return false
}

// typeWithClause reports whether an entry of a list of results is a type with a clause, and not a
// name with the type `from`: `Row from t`, or `Table[int] from t`.
func (p *parser) typeWithClause() bool {
	if p.tok().Kind != Ident {
		return false
	}
	if p.peek().Kind != LeftBracket {
		return p.clauseAt(p.pos + 1)
	}
	end := p.closing(p.pos + 1)
	return end >= 0 && p.clauseAt(end+1)
}

// closing returns the index of the token that closes the bracket at token i, or -1
// when the file ends first.
func (p *parser) closing(i int) int {
	depth := 0
	for ; i < len(p.toks); i++ {
		switch p.toks[i].Kind {
		case LeftParen, LeftBracket, LeftBrace:
			depth++
		case RightParen, RightBracket, RightBrace:
			depth--
			if depth == 0 {
				return i
			}
		case EOF:
			return -1
		}
	}
	return -1
}

// kindAt returns the kind of token i, and EOF past the last one.
func (p *parser) kindAt(i int) Kind {
	if i < 0 || i >= len(p.toks) {
		return EOF
	}
	return p.toks[i].Kind
}

// typeTermIn reports whether the tokens from i up to end hold, between `|`, a term that
// is written as only a type is: a `~T` term, or a slice, array, map, function, channel,
// struct or interface type that ends where the term ends. `[3]int{}` is a literal and
// `[]byte(s)` a conversion, so neither is one; a name and `*T` are none either, since an
// expression is written the same way.
func (p *parser) typeTermIn(i int, end int) bool {
	for i < end {
		stop := i
		depth := 0
		for stop < end && (depth > 0 || p.toks[stop].Kind != Or) {
			switch p.toks[stop].Kind {
			case LeftParen, LeftBracket, LeftBrace:
				depth++
			case RightParen, RightBracket, RightBrace:
				depth--
			}
			stop++
		}
		switch p.toks[i].Kind {
		case Tilde:
			return true
		case LeftBracket, Map, Func, Chan, Arrow, Struct, Interface:
			if p.typeEnd(i, 0) == stop {
				return true
			}
		case LeftParen:
			if inner := p.closing(i); inner == stop-1 && p.typeTermIn(i+1, inner) {
				return true
			}
		}
		i = stop + 1
	}
	return false
}

// typeEnd returns the index of the token after the type that starts at token i, or -1
// when no type is written there. It follows the shape of a type and reads no names.
func (p *parser) typeEnd(i int, depth int) int {
	if depth > 64 {
		return -1
	}
	if p.startsShared(i) {
		return p.typeEnd(i+1, depth+1)
	}
	switch p.kindAt(i) {
	case Ident:
		i++
		if p.kindAt(i) == Period && p.kindAt(i+1) == Ident {
			i += 2
		}
		if p.kindAt(i) == LeftBracket && p.toks[i].Span.Start == p.toks[i-1].Span.End {
			i = p.closing(i) + 1
		}
	case Mul:
		i = p.typeEnd(i+1, depth+1)
	case Chan:
		if p.kindAt(i+1) == Arrow {
			i++
		}
		i = p.typeEnd(i+1, depth+1)
	case Arrow:
		if p.kindAt(i+1) != Chan {
			return -1
		}
		i = p.typeEnd(i+2, depth+1)
	case LeftBracket:
		i = p.closing(i)
		if i >= 0 {
			i = p.typeEnd(i+1, depth+1)
		}
	case Map:
		if p.kindAt(i+1) != LeftBracket {
			return -1
		}
		i = p.closing(i + 1)
		if i >= 0 {
			i = p.typeEnd(i+1, depth+1)
		}
	case Struct, Interface:
		if p.kindAt(i+1) != LeftBrace {
			return -1
		}
		i = p.closing(i+1) + 1
	case LeftParen:
		i = p.closing(i) + 1
	case Func:
		if p.kindAt(i+1) != LeftParen {
			return -1
		}
		i = p.closing(i+1) + 1
		if i <= 0 {
			return -1
		}
		if p.kindAt(i) == LeftParen {
			i = p.closing(i) + 1
		} else if result := p.typeEnd(i, depth+1); result > 0 {
			i = result
		}
		if i > 0 && p.kindAt(i) == Not {
			i = p.typeEnd(i+1, depth+1)
		}
	default:
		return -1
	}
	if i <= 0 {
		return -1
	}
	for p.kindAt(i) == Question {
		i++
	}
	return i
}

// TypeParameters = "[" TypeParamDecl { "," TypeParamDecl } [ "," ] "]" .
// TypeParamDecl  = IdentifierList TypeUnion .
//
// The list of type parameters of a function, a method or a type, read at its `[`. what
// names the declaration for the messages.
func (p *parser) typeParams(what string) (int32, bool) {
	open := p.tok()
	p.advance()
	p.parens++
	groups := []int32{}
	if p.tok().Kind == RightBracket {
		p.fail(diag.Diagnostic{
			Code:    diag.UnexpectedToken,
			Message: "the list of type parameters is empty",
			Primary: diag.Label{Span: source.Span{Start: open.Span.Start, End: p.tok().Span.End}, Text: "expected a type parameter, as in `[T any]`"},
			Notes:   []string{"brackets after the name of a " + what + " hold its type parameters, each a name and the constraint its type arguments satisfy"},
			Fixes:   []diag.Fix{{Span: source.Span{Start: open.Span.Start, End: p.tok().Span.End}, Replacement: "", Text: "remove the brackets"}},
		})
		return 0, false
	}
	for {
		start := p.tok().Span.Start
		if p.tok().Kind != Ident {
			d := p.expected("the name of a type parameter", "a type parameter is a name and its constraint, as in `T any`")
			d.Related = []diag.Label{{Span: open.Span, Text: "the list of type parameters starts here"}}
			p.fail(d)
			return 0, false
		}
		names := []int32{p.ident()}
		for p.tok().Kind == Comma && p.peek().Kind == Ident {
			p.advance()
			names = append(names, p.ident())
		}
		if k := p.tok().Kind; k == RightBracket || k == Comma {
			// `[T]`, `[T, U]`, `[T any, U]`: Go asks for the constraint too.
			last := p.tree.Nodes[names[len(names)-1]]
			text := p.tree.Name(names[len(names)-1])
			p.fail(diag.Diagnostic{
				Code:    diag.UnexpectedToken,
				Message: "the type parameter `" + text + "` has no constraint",
				Primary: diag.Label{Span: last.Span, Text: "expected a constraint after this"},
				Notes:   []string{"a constraint says which types the parameter may stand for, and so what the " + what + " may do with a value of it; `any` admits every type"},
				Fixes:   []diag.Fix{{Span: source.Span{Start: last.Span.End, End: last.Span.End}, Replacement: " any", Text: "admit every type"}},
			})
			return 0, false
		}
		if !p.startsType(p.tok()) && p.tok().Kind != Tilde {
			d := p.expected("a constraint", "the constraint of `"+p.tree.Name(names[0])+"` goes here, as in `"+p.tree.Name(names[0])+" any`")
			d.Related = []diag.Label{{Span: open.Span, Text: "the list of type parameters starts here"}}
			p.fail(d)
			return 0, false
		}
		constraint, ok := p.typeElem()
		if !ok {
			return 0, false
		}
		groups = append(groups, p.add(Node{Kind: NodeTypeParam, Span: p.span(start), A: p.addList(names), B: constraint}))
		if !p.separator(open, "list of type parameters", "type parameter", RightBracket) {
			return 0, false
		}
		if p.tok().Kind == RightBracket {
			break
		}
	}
	p.advance()
	p.parens--
	return p.addList(groups), true
}

// TypeUnion = TypeTerm { "|" TypeTerm } .
// TypeTerm  = [ "~" ] PlainType .
//
// A constraint as it is written in a list of type parameters: one type, or a union of
// terms. One term without `~` is that type; anything else is a NodeUnion.
func (p *parser) typeElem() (int32, bool) {
	start := p.tok().Span.Start
	terms := []int32{}
	tilde := false
	for {
		term, marked, ok := p.typeTerm(len(terms) > 0)
		if !ok {
			return 0, false
		}
		tilde = tilde || marked
		terms = append(terms, term)
		if p.tok().Kind != Or {
			break
		}
		p.advance()
	}
	if len(terms) == 1 && !tilde {
		return terms[0], true
	}
	return p.add(Node{Kind: NodeUnion, Span: p.span(start), A: p.addList(terms)}), true
}

// typeTerm reads one term of a union; after says that a `|` stands before it. The
// second result says that the term is written with `~`.
func (p *parser) typeTerm(after bool) (int32, bool, bool) {
	start := p.tok().Span.Start
	tilde := p.tok().Kind == Tilde
	if tilde {
		p.advance()
	}
	if !p.startsType(p.tok()) {
		what, label := "a type", "a term of a constraint is a type, as in `int | string`"
		switch {
		case tilde:
			what, label = "a type after `~`", "`~T` stands for every type whose underlying type is `T`"
		case after:
			what, label = "a type after `|`", "the next term of the union goes here"
		}
		p.fail(p.expected(what, label))
		return 0, false, false
	}
	term, ok := p.plainType()
	if !ok {
		return 0, false, false
	}
	if tilde {
		term = p.add(Node{Kind: NodeTilde, Span: p.span(start), A: term})
	}
	return term, tilde, true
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
	// A type that is no name, where the integer type goes: `enum *int {`. The word is
	// taken for the keyword, so that the message is about the enum. `enum[` is left
	// alone: it could be a type named enum with its type arguments.
	switch k := p.peek().Kind; {
	case k == Mul || k == Struct || k == Map || k == Func || k == Chan || k == Arrow || k == Interface:
		return true
	case k == LeftBracket && p.peekAt(2).Kind == RightBracket:
		return true
	case k == Ident && p.peekAt(2).Kind == Question && p.peekAt(3).Kind == LeftBrace:
		return true
	}
	return false
}

// EnumType   = "enum" [ TypeName ] "{" { EnumMember ";" } "}" .
// EnumMember = IdentifierList [ [ Type ] "=" ExpressionList ] .
//
// A closed enum (specification, Enums). Its members are written as the lines of a
// `const` block are, and are kept as such: the checker gives them `iota` and the
// expression of the line before. A type in a member is read so that the checker can
// say where the type of the members is written. The semicolon before the closing
// brace may be left out. startsEnum has seen the brace.
func (p *parser) enumType() (int32, bool) {
	p.mark(ClassKeyword)
	keyword := p.tok()
	start := keyword.Span.Start
	p.advance()
	underlying := int32(0)
	if p.tok().Kind != LeftBrace {
		from := p.tok().Span.Start
		t, ok := p.parseType()
		if !ok {
			return 0, false
		}
		if k := p.tree.Node(t).Kind; k != NodeIdent && k != NodeSelector {
			at := source.Span{Start: from, End: p.tree.Node(t).Span.End}
			p.fail(diag.Diagnostic{
				Code:    diag.BadEnum,
				Message: "an enum is declared over `" + p.file.Slice(at) + "`, which is no integer type",
				Primary: diag.Label{Span: at, Text: "expected an integer type"},
				Related: []diag.Label{{Span: keyword.Span, Text: "the type after `enum` is what the members are stored as"}},
				Notes:   []string{"the members of a closed enum are stored as the integer type that follows `enum`, and as an `int` when none is written"},
				Help:    []string{"write an integer type, as in `enum uint8 { ... }`, or leave the type out"},
			})
			return 0, false
		}
		underlying = t
	}
	open := p.tok()
	p.advance()
	p.braces++
	members := []int32{}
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
				Help:    []string{"add `}` after the last member of the enum"},
			})
			return 0, false
		}
		if k := tok.Kind; k == Func || k == Type || k == Var || k == Const || k == Import || k == Package {
			// The next declaration of the file: the body was never closed.
			d := diag.Diagnostic{
				Code:    diag.UnexpectedToken,
				Message: "expected `}`, found `" + k.String() + "`",
				Primary: diag.Label{Span: tok.Span, Text: "a declaration begins here, and the enum above it is still open"},
				Related: []diag.Label{{Span: open.Span, Text: "this `{` has no matching `}`"}},
				Help:    []string{"add `}` after the last member of the enum"},
			}
			if len(members) > 0 {
				end := p.tree.Node(members[len(members)-1]).Span.End
				d.Help = []string{}
				d.Fixes = []diag.Fix{{Span: source.Span{Start: end, End: end}, Replacement: "\n}", Text: "close the enum after its last member"}}
			}
			p.fail(d)
			return 0, false
		}
		member, ok := p.enumMember()
		if !ok {
			return 0, false
		}
		members = append(members, member)
		if k := p.tok().Kind; k != Semicolon && k != RightBrace {
			p.fail(p.expected("the end of the line", "each member is declared on a line of its own, or after `;`"))
			return 0, false
		}
	}
	p.advance()
	p.braces--
	return p.add(Node{Kind: NodeEnumType, Span: p.span(start), A: underlying, B: p.addList(members)}), true
}

// enumMember parses one line of a closed enum: the names it declares and, when it
// gives them values, the expressions.
func (p *parser) enumMember() (int32, bool) {
	tok := p.tok()
	switch {
	case tok.Kind == Ident:
	case tok.Kind.IsKeyword():
		p.fail(diag.Diagnostic{
			Code:    diag.UnexpectedToken,
			Message: "`" + tok.Kind.String() + "` is a keyword and cannot be the name of a member",
			Primary: diag.Label{Span: tok.Span, Text: "expected the name of a member here"},
			Help:    []string{"keywords are reserved words of the language; choose another name"},
		})
		return 0, false
	default:
		p.fail(p.expected("the name of a member", "each line of an enum declares a member, as in `Idle` or `Idle = 1`"))
		return 0, false
	}
	start := tok.Span.Start
	last := tok.Span
	names := []int32{p.ident()}
	commas := []source.Span{}
	for p.tok().Kind == Comma {
		comma := p.tok()
		commas = append(commas, comma.Span)
		p.advance()
		if p.tok().Kind == Ident {
			last = p.tok().Span
			names = append(names, p.ident())
			continue
		}
		d := p.expected("the name of a member after `,`", "a name must follow the `,`")
		d.Related = []diag.Label{{Span: comma.Span, Text: "a comma joins the names that one line declares"}}
		if k := p.tok().Kind; k == RightBrace || k == Semicolon {
			// The comma that ends a line in other languages.
			d.Message = "the members of an enum are not separated by commas"
			d.Primary = diag.Label{Span: comma.Span, Text: "expected the end of the line or `;`"}
			d.Related = []diag.Label{}
			d.Notes = []string{"each member is declared on a line of its own, or after `;`; a comma joins the names that one line declares, as in `A, B = 1, 2`"}
			// Every comma of the list goes: one that ends a line leaves the line
			// break, and one between two members of a line becomes a `;`.
			text := p.file.Text
			fixed := ""
			for i, c := range commas {
				if i > 0 {
					fixed += text[commas[i-1].End:c.Start]
				}
				next := len(text)
				if i+1 < len(commas) {
					next = commas[i+1].Start
				} else if at := p.tok().Span.Start; at <= len(text) {
					next = at
				}
				if !strings.Contains(text[c.End:next], "\n") && i+1 < len(commas) {
					fixed += ";"
				}
			}
			label := "remove the `,`"
			if len(commas) > 1 {
				label = "remove the commas: each member stands on a line of its own, or after `;`"
			}
			d.Fixes = []diag.Fix{{Span: source.Span{Start: commas[0].Start, End: comma.Span.End}, Replacement: fixed, Text: label}}
		}
		p.fail(d)
		return 0, false
	}
	typ := int32(0)
	if k := p.tok().Kind; k != Assign && k != Define && k != Semicolon && k != RightBrace && k != EOF {
		second := p.tok()
		t, ok := p.parseType()
		if !ok {
			return 0, false
		}
		typ = t
		if k := p.tok().Kind; second.Kind == Ident && k != Assign && k != Define {
			// A name after a name, and no value: a second member on the line, and
			// no type that a member would be written with.
			p.fail(diag.Diagnostic{
				Code:    diag.UnexpectedToken,
				Message: "two members of an enum are declared on one line",
				Primary: diag.Label{Span: second.Span, Text: "expected the end of the line or `;` before this"},
				Notes:   []string{"each member is declared on a line of its own, or after `;`"},
				Fixes:   []diag.Fix{{Span: source.Span{Start: last.End, End: last.End}, Replacement: ";", Text: "separate the members with `;`"}},
			})
			return 0, false
		}
	}
	values := []int32{}
	switch p.tok().Kind {
	case Define:
		p.fail(diag.Diagnostic{
			Code:    diag.UnexpectedToken,
			Message: "a member of an enum is given its value with `=`, not `:=`",
			Primary: diag.Label{Span: p.tok().Span, Text: "expected `=`"},
			Fixes:   []diag.Fix{{Span: p.tok().Span, Replacement: "=", Text: "write `=`"}},
		})
		return 0, false
	case Assign:
		op := p.tok()
		p.advance()
		if !p.valueAfter(op) {
			return 0, false
		}
		list, ok := p.expressionList("a value")
		if !ok {
			return 0, false
		}
		values = list
	}
	return p.add(Node{Kind: NodeConstSpec, Span: p.span(start), A: p.addList(names), B: typ, C: p.addList(values)}), true
}

// TypeSpec       = identifier ( [ TypeParameters ] ( [ "=" ] Type | ViewType ) | EnumType ) .
// ViewType       = "view" StructType .
// TypeParameters = "[" TypeParamDecl { "," TypeParamDecl } [ "," ] "]" .
// TypeParamDecl  = IdentifierList TypeUnion .
func (p *parser) typeSpec(keyword Token, grouped bool) (int32, bool) {
	if !p.declared(keyword, grouped, "type", "type Celsius float64") {
		return 0, false
	}
	start := p.tok().Span.Start
	name := p.ident()
	flag := uint32(0)
	tparams := int32(0)
	if p.startsTypeParameters() {
		list := p.group()
		params, ok := p.typeParams("type")
		if !ok {
			return 0, false
		}
		tparams = params
		if p.startsEnum() {
			text := p.tree.Name(name)
			p.fail(diag.Diagnostic{
				Code:    diag.UnexpectedToken,
				Message: "the enum `" + text + "` has type parameters",
				Primary: diag.Label{Span: list, Text: "an enum takes no type parameters"},
				Related: []diag.Label{{Span: p.tok().Span, Text: "`enum` makes `" + text + "` one type with the members listed here"}},
				Notes:   []string{"the members of an enum are constants of the package, each of the type `" + text + "`; with type parameters there would be a type for each list of type arguments, and no one type for a member to have"},
				Fixes:   []diag.Fix{{Span: list, Replacement: "", Text: "remove the type parameters"}},
			})
			return 0, false
		}
	}
	if p.tok().Kind == Assign {
		flag = FlagAlias
		p.advance()
	}
	if flag == 0 && p.isWord(p.tok(), "view") && p.peek().Kind == Struct {
		p.mark(ClassOwnership)
		p.advance()
		typ, ok := p.structType(FlagView)
		if !ok {
			return 0, false
		}
		return p.add(Node{Kind: NodeTypeSpec, Span: p.span(start), A: name, B: typ, C: tparams}), true
	}
	if flag == 0 && p.startsEnum() {
		typ, ok := p.enumType()
		if !ok {
			return 0, false
		}
		return p.add(Node{Kind: NodeTypeSpec, Span: p.span(start), A: name, B: typ, C: tparams}), true
	}
	if word := p.tok(); flag == 0 && (p.isWord(word, "closed") || p.isWord(word, "open")) && p.isWord(p.peek(), "enum") {
		text := p.file.Slice(word.Span)
		d := diag.Diagnostic{
			Code:    diag.UnexpectedToken,
			Message: "`" + text + "` is written in front of `enum`, which takes no word before it",
			Primary: diag.Label{Span: word.Span, Text: "every enum is closed"},
			Notes:   []string{"a type declared with `enum` has the values of its members and no others, so a `switch` that names them all needs no `default`"},
		}
		if text == "closed" {
			d.Fixes = []diag.Fix{{Span: source.Span{Start: word.Span.Start, End: p.peek().Span.Start}, Replacement: "", Text: "write `enum` alone"}}
		} else {
			d.Help = []string{"for a type that takes other values too, declare an integer type and constants of it: `type " + p.tree.Name(name) + " int`, and `const ( ... )`"}
		}
		p.fail(d)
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
	return p.add(Node{Kind: NodeTypeSpec, Flag: flag, Span: p.span(start), A: name, B: typ, C: tparams}), true
}

// ---- Functions and methods

// FunctionDecl = [ "unsafe" ] "func" identifier [ TypeParameters ] Signature Block .
// MethodDecl   = [ "unsafe" ] "func" Receiver identifier [ TypeParameters ] Signature Block .
//
// The declaration starts at start: at `func`, or at the `unsafe` before it, which the
// caller has consumed and which flag says.
func (p *parser) funcDecl(start int, flag uint32) (int32, bool) {
	keyword := p.tok()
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
	tparams, listStart := int32(0), p.tok().Span.Start
	if p.tok().Kind == LeftBracket {
		params, ok := p.typeParams(what)
		if !ok {
			return 0, false
		}
		tparams = params
	}
	if p.tok().Kind != LeftParen {
		p.fail(p.expected("`(`", "a "+what+" name is followed by its parameter list"))
		return 0, false
	}
	signature, single, ok := p.signatureOf(true)
	if !ok {
		return 0, false
	}
	if single && !p.clauseOfDeclaration(signature, name, what) {
		return 0, false
	}
	if tparams != 0 {
		// The type parameters belong to the signature, which reaches from their `[`.
		sig := p.tree.Nodes[signature]
		sig.D, sig.Span.Start = tparams, listStart
		p.tree.Nodes[signature] = sig
	}
	signatureEnd := p.previousEnd(start)
	if !p.openBrace(start, "a function body", "the signature", "declaration") {
		tok := p.tok()
		switch {
		case p.quiet:
		case tok.Kind == Semicolon && p.isWord(p.peek(), "from"):
			p.fail(diag.Diagnostic{
				Code:    diag.UnexpectedToken,
				Message: "the `from` clause of `" + p.tree.Name(name) + "` stands on a line of its own",
				Primary: diag.Label{Span: p.peek().Span, Text: "this belongs to the line on which the signature ends"},
				Related: []diag.Label{{Span: source.Span{Start: start, End: signatureEnd}, Text: "the end of this line ends the signature"}},
				Fixes:   []diag.Fix{{Span: source.Span{Start: signatureEnd, End: p.peek().Span.Start}, Replacement: " ", Text: "write the clause behind the result"}},
			})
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
			sig := p.tree.Nodes[signature]
			switch {
			case tok.Kind == Comma && p.tree.ListLen(sig.B) == 1 && sig.C == 0 && p.toks[p.pos-1].Kind != RightParen:
				d = p.severalResults(sig)
			case sig.E != 0 && p.isWord(tok, "from"):
				d.Help = []string{"one clause names everything that the result may borrow from, in parentheses: `from (a, b)`"}
				if named := p.tree.Nodes[sig.E]; p.peek().Kind == Ident && p.peekAt(2).Kind == LeftBrace && p.tree.ListLen(named.A) == 1 {
					first := p.file.Slice(p.tree.Nodes[p.tree.ListAt(named.A, 0)].Span)
					d.Help = []string{}
					d.Fixes = []diag.Fix{{Span: source.Span{Start: named.Span.Start, End: p.peek().Span.End}, Replacement: "from (" + first + ", " + p.file.Slice(p.peek().Span) + ")", Text: "one clause names everything that the result may borrow from, in parentheses"}}
				}
			case sig.E != 0 && tok.Kind == Question:
				d.Help = []string{"the clause ends the signature, and stands behind the whole result: `Row? from t`"}
			case sig.E != 0 && tok.Kind == Not:
				d.Help = []string{"the clause ends the signature, and stands behind the whole result: `Row ! error from t`"}
			case sig.E != 0 && p.startsType(tok) && p.tree.ListLen(sig.B) == 0:
				d.Help = []string{"the clause ends the signature, and stands behind the result: `Row from t`"}
			case tok.Kind == And && p.tree.ListLen(sig.B) == 0:
				d.Help = []string{"a result is written with its type alone; to lend the caller a place of a parameter, name the parameter behind the type, as in `Row from t`"}
			}
			p.fail(d)
		}
		return 0, false
	}
	outer := p.noResult
	p.noResult = p.returnsNothing(signature)
	body := p.block()
	p.noResult = outer
	return p.add(Node{Kind: NodeFuncDecl, Flag: flag, Span: p.span(start), A: name, B: signature, C: body, D: receiver}), true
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
	flag := uint32(0)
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
		if flag == 0 && p.modeFirst(p.pos-1, 1) {
			return 0, false
		}
	}
	if p.tok().Kind == Mul {
		p.pointerReceiver(name, flag)
		return 0, false
	}
	p.inRecv = true
	typ, ok := p.parseType()
	p.inRecv = false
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
func (p *parser) pointerReceiver(name int32, flag uint32) {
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
		d.Help = []string{"a method that only reads its receiver is declared without a mode: remove the `*`"}
	case name != 0:
		d.Fixes = []diag.Fix{{Span: star.Span, Replacement: "", Text: "remove the `*`"}}
	default:
		d.Help = []string{"name the receiver and declare it `inout`, as in `(x inout " + typeName + ")`"}
	}
	p.fail(d)
}

// Signature  = Parameters [ Result ] [ "!" PlainType ] [ FromClause ] .
// Result     = "(" [ ResultList [ "," ] ] ")" | PlainType .
// ResultList = ResultDecl { "," ResultDecl } .
// ResultDecl = ParameterDecl [ FromClause ] .
// FromClause = "from" ( Source | "(" Source { "," Source } [ "," ] ")" ) .
// Source     = [ "&" ] identifier { "." identifier } .
//
// The type after `!` is the error the function may return in place of its results.
// The name after `from` is the parameter, or the receiver, that the result borrows
// from. With `&` in front of the name of a view, the result borrows the view itself.
// A clause behind the results is about all of them, and one in the list about the result in
// front of it alone.
// The second result says whether the signature has one result written without
// parentheses.
func (p *parser) signature() (int32, bool, bool) {
	return p.signatureOf(false)
}

// signatureOf is signature. declared says that the signature ends a line, or stands before
// the body of a function, so that no comma after it belongs to a list around it.
func (p *parser) signatureOf(declared bool) (int32, bool, bool) {
	start := p.tok().Span.Start
	was := p.hasName
	p.dots, p.hasName = false, declared
	params, ok := p.parameters("parameter")
	flag := uint32(0)
	if p.dots {
		flag = FlagVariadic
	}
	p.dots, p.hasName = false, was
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
			held := source.Span{Start: tok.Span.Start, End: mark.Span.Start}
			fixes, help := []diag.Fix{{Span: whole, Replacement: "(" + p.file.Slice(whole) + ")", Text: "for one optional result, put the whole type in parentheses"}}, []string{}
			switch {
			case len(results) != 1:
				fixes = []diag.Fix{}
				help = append(help, "for several results of which none may be there, return one struct that holds them, as in `Pair?`", "or say why there is none: a function that returns `"+strings.TrimSpace(p.file.Slice(held))+" ! error` returns all of them, or an error")
			case p.tree.ListLen(p.tree.Nodes[results[0]].A) > 0:
				typ := p.tree.Nodes[p.tree.Nodes[results[0]].B].Span
				fixes[0] = diag.Fix{Span: whole, Replacement: p.file.Slice(source.Span{Start: tok.Span.Start, End: typ.End}) + "?)", Text: "for one optional result with a name, write the `?` behind its type"}
			}
			p.fail(diag.Diagnostic{
				Code:    diag.UnexpectedToken,
				Message: "`?` cannot follow the list of results",
				Primary: diag.Label{Span: mark.Span, Text: "this `?` has no type on its left"},
				Related: []diag.Label{{Span: source.Span{Start: tok.Span.Start, End: mark.Span.Start}, Text: "the parentheses after the parameters hold the results of the function"}},
				Notes:   []string{"after the parameters, `(` opens the list of results; a type that itself starts with `(` stands inside that list"},
				Help:    help,
				Fixes:   fixes,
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
	from := int32(0)
	// After a result the word can only be the clause. With no result,
	// `func f() from {` is a function whose result has the type `from`.
	if p.isWord(p.tok(), "from") && (p.peek().Kind != LeftBrace || len(results) > 0 || failure != 0) {
		f, ok := p.fromClause(declared)
		if !ok {
			return 0, false, false
		}
		from = f
		if p.clausesMixed(results, from) {
			return 0, false, false
		}
	}
	return p.add(Node{Kind: NodeSignature, Flag: flag, Span: p.span(start), A: p.addList(params), B: p.addList(results), C: failure, E: from}), single, true
}

// clausesMixed reports a signature that has a clause in the list of its results, and one behind
// it, and returns whether there is one in the list.
func (p *parser) clausesMixed(results []int32, from int32) bool {
	for _, r := range results {
		n := p.tree.Nodes[r]
		if n.C == 0 {
			continue
		}
		p.fail(diag.Diagnostic{
			Code:    diag.UnexpectedToken,
			Message: "a signature has its `from` clauses in the list of results, or one behind it, and not both",
			Primary: diag.Label{Span: p.tree.Nodes[from].Span, Text: "this clause is about every result"},
			Related: []diag.Label{{Span: p.tree.Nodes[n.C].Span, Text: "this one is about the result in front of it"}},
			Notes:   []string{"with clauses in the list, a result without one is a value of its own, which the caller comes to own"},
			Help:    []string{"write a clause behind each result that borrows, and none behind the list"},
		})
		return true
	}
	return false
}

// severalResults words what is wrong with a list of results that has no parentheses, where the parser
// stands at the comma behind the first one.
func (p *parser) severalResults(sig Node) diag.Diagnostic {
	first := p.tree.Nodes[p.tree.ListAt(sig.B, 0)].Span
	end := p.pos
	for depth := 0; p.kindAt(end) != EOF && p.kindAt(end) != Semicolon && (depth > 0 || p.kindAt(end) != LeftBrace); end++ {
		switch p.kindAt(end) {
		case LeftParen, LeftBracket:
			depth++
		case RightParen, RightBracket:
			depth--
		}
	}
	all := source.Span{Start: first.Start, End: p.toks[end-1].Span.End}
	d := diag.Diagnostic{
		Code:    diag.UnexpectedToken,
		Message: "several results stand in parentheses",
		Primary: diag.Label{Span: all, Text: "a list without parentheses"},
		Notes:   []string{"without parentheses a signature ends behind its first result, and the body follows"},
	}
	if p.toks[end-1].Kind != Comma && p.kindAt(end) == LeftBrace {
		d.Fixes = []diag.Fix{{Span: all, Replacement: "(" + p.file.Slice(all) + ")", Text: "put the results in parentheses"}}
	}
	return d
}

// clauseInFront reports a `from` clause that stands in front of the type of its result, as in
// `(from a []byte)`, and returns whether there is one. A result may be named `from`, and its type
// follows then: nothing that begins a type stands behind that.
func (p *parser) clauseInFront(entries []paramEntry) bool {
	if !p.isWord(p.tok(), "from") || p.peek().Kind != Ident && p.peek().Kind != LeftParen || p.isWord(p.peek(), "from") {
		return false // in `(from from t)` the first word is a type
	}
	at := p.pos + 2 // behind the name, or the names in parentheses
	if p.peek().Kind == LeftParen {
		at = p.closing(p.pos+1) + 1
	} else if p.kindAt(at) == LeftBracket && p.kindAt(at+1) != RightBracket {
		// `from Table[int]` is a name and its type, `from a [4]int` a clause and the type.
		end := p.closing(at)
		if end < 0 || !p.startsType(p.toks[end+1]) {
			return false
		}
	}
	if at <= p.pos || at >= len(p.toks) || p.kindAt(at) == LeftParen || !p.startsType(p.toks[at]) {
		return false
	}
	clause := source.Span{Start: p.tok().Span.Start, End: p.toks[at-1].Span.End}
	d := diag.Diagnostic{
		Code:    diag.UnexpectedToken,
		Message: "a `from` clause stands behind the type of its result, and not in front of it",
		Primary: diag.Label{Span: clause, Text: "the type of the result stands first"},
	}
	for p.pos < at {
		p.advance()
	}
	typ, ok := p.parseType()
	if !ok {
		return true
	}
	named := false
	for _, e := range entries {
		named = named || e.name != 0 && p.tree.Name(e.name) == "from"
	}
	whole := source.Span{Start: clause.Start, End: p.tree.Nodes[typ].Span.End}
	if named {
		// `(from a, from b []byte)`: the type is written once, for both.
		d.Help = []string{"write the type of each result, with its clause behind it, as in `([]byte from a, []byte from b)`"}
	} else {
		d.Fixes = []diag.Fix{{Span: whole, Replacement: p.file.Slice(p.tree.Nodes[typ].Span) + " " + p.file.Slice(clause), Text: "write the type first"}}
	}
	p.fail(d)
	return true
}

// clauseOfParameter reports a `from` clause that stands behind the parameter e.
func (p *parser) clauseOfParameter(e paramEntry) {
	name := "the parameter"
	if e.name != 0 {
		name = "`" + p.tree.Name(e.name) + "`"
	}
	p.fail(diag.Diagnostic{
		Code:    diag.UnexpectedToken,
		Message: "a `from` clause stands behind a parameter",
		Primary: diag.Label{Span: source.Span{Start: p.tok().Span.Start, End: p.peek().Span.End}, Text: "only what a function returns has a clause"},
		Related: []diag.Label{{Span: p.tree.Nodes[e.typ].Span, Text: "this is the type of " + name}},
		Notes:   []string{"the clause names the parameter that a result borrows from, so that the caller keeps it in use for as long as the result"},
		Help:    []string{"write the clause behind the result that borrows, as in `func first(s []int) []int from s`"},
	})
}

// fromClause parses the `from` clause of a signature or of one result: the word, and the name of
// the parameter or the receiver that the result borrows from, or of a field in it, as in
// `from r.buf`, or several in parentheses.
// Without them a comma would belong to the clause or to the list that the signature stands
// in, as in `func f(g func(a []byte) []byte from a, b []byte)`. Where it can only belong to
// the clause, declared is set, and the message says what is missing.
func (p *parser) fromClause(declared bool) (int32, bool) {
	word := p.tok()
	p.mark(ClassOwnership)
	p.advance()
	listed := p.tok().Kind == LeftParen
	open := p.tok().Span
	if listed {
		p.advance()
	}
	names := []int32{}
	first, commas := p.tok().Span, false
	for {
		lent := uint32(0)
		if p.tok().Kind == And && p.peek().Kind == Ident {
			lent = FlagView
			p.mark(ClassBorrow)
			p.advance()
		}
		if p.tok().Kind != Ident {
			p.fail(diag.Diagnostic{
				Code:    diag.UnexpectedToken,
				Message: "`from` is not followed by the name of a parameter",
				Primary: diag.Label{Span: p.tok().Span, Text: "the name of a parameter or of the receiver is expected here"},
				Related: []diag.Label{{Span: word.Span, Text: "`from` says which parameter the result borrows from"}},
				Notes:   []string{"a function whose result borrows from one of its parameters names that parameter after its result, as in `func (s Set) All() iter.Seq[int] from s`"},
			})
			return 0, false
		}
		named, ok := p.sourceName(word)
		if !ok {
			return 0, false
		}
		p.tree.Nodes[named].Flag |= lent
		names = append(names, named)
		if p.tok().Kind != Comma || !listed && !(declared && (p.peek().Kind == Ident || p.peek().Kind == And)) && !p.namesOfLiteral() {
			break
		}
		commas = true
		p.advance()
		if listed && p.tok().Kind == RightParen {
			break // a comma after the last one, as every list may have
		}
	}
	if commas && !listed {
		all := source.Span{Start: first.Start, End: p.toks[p.pos-1].Span.End}
		p.fail(diag.Diagnostic{
			Code:    diag.UnexpectedToken,
			Message: "several names after `from` stand in parentheses",
			Primary: diag.Label{Span: all, Text: "a list without parentheses"},
			Related: []diag.Label{{Span: word.Span, Text: "`from` says which parameter the result borrows from"}},
			Notes:   []string{"in a list of parameters, a comma after the clause of a function type starts the next parameter"},
			Fixes:   []diag.Fix{{Span: all, Replacement: "(" + p.file.Slice(all) + ")", Text: "put the names in parentheses"}},
		})
		return 0, false
	}
	if listed {
		if p.tok().Kind != RightParen {
			d := p.expected("`)`", "the names after `from` end here")
			d.Related = append(d.Related, diag.Label{Span: open, Text: "the list starts here"})
			if end := p.toks[p.pos-1].Span.End; p.tok().Kind == Semicolon {
				d.Fixes = []diag.Fix{{Span: source.Span{Start: end, End: end}, Replacement: ",", Text: "in a list that goes over several lines, a comma stands behind the last name as well"}}
			}
			p.fail(d)
			return 0, false
		}
		p.advance()
	}
	return p.add(Node{Kind: NodeFrom, Span: p.span(word.Span.Start), A: p.addList(names)}), true
}

// sourceName parses a name of a `from` clause, which stands after word: the parameter, and the
// fields that lead to the part of it that is lent, as a selector.
func (p *parser) sourceName(word Token) (int32, bool) {
	start := p.tok().Span.Start
	node := p.ident()
	for p.tok().Kind == Period && p.peek().Kind == Ident {
		p.advance()
		field := p.ident()
		node = p.add(Node{Kind: NodeSelector, Span: p.span(start), A: node, B: field})
	}
	tok := p.tok()
	if tok.Kind != Period && (tok.Kind != LeftBracket && tok.Kind != LeftParen || tok.Span.Start != p.previousEnd(0)) {
		return node, true
	}
	span := p.span(start)
	name := p.file.Slice(span)
	d := diag.Diagnostic{
		Code:    diag.UnexpectedToken,
		Message: "a `from` clause names a parameter or a field of one, and nothing inside of it",
		Primary: diag.Label{Span: tok.Span, Text: "the name ends before this"},
		Related: []diag.Label{{Span: word.Span, Text: "`from` says which parameter the result borrows from"}},
		Notes:   []string{"the caller keeps lent what the clause names. Which element of a slice or a map a result refers to is found out while the program runs, so the clause names all of them: `from " + name + "`"},
	}
	switch tok.Kind {
	case Period:
		d.Message = "the name of a field goes after the `.` in a `from` clause"
		d.Primary = diag.Label{Span: p.peek().Span, Text: "expected a name here, found " + p.describe(p.peek())}
		d.Notes = []string{"`from r.buf` names a field of the parameter `r`: the result borrows from there, and the rest of `r` stays free"}
	case LeftParen:
		d.Notes = []string{"the caller keeps lent what the clause names, which is a place: what a call returns is none"}
	}
	p.fail(d)
	return 0, false
}

// namesOfLiteral reports whether a comma behind a name of a `from` clause goes on with names of
// the same clause, up to the body of a function literal: `func(a []int, b []int) int from a, b {`.
// No list that a function type stands in has a name before a brace there.
func (p *parser) namesOfLiteral() bool {
	n := 0
	for p.peekAt(n).Kind == Comma {
		n++
		if p.peekAt(n).Kind == And {
			n++
		}
		if p.peekAt(n).Kind != Ident {
			return false
		}
		n++
		for p.peekAt(n).Kind == Period && p.peekAt(n+1).Kind == Ident {
			n += 2
		}
	}
	switch p.peekAt(n).Kind {
	case LeftBrace, Semicolon, EOF, Assign:
		return n > 0
	}
	return false
}

// clauseOfDeclaration reports a `from` clause that was meant for the declaration name
// and that the function type of its result has taken, and returns whether there is no
// such clause. What follows a function type that is written out is part of that type,
// as its result and its `! E` are, so `func (s Set) All() func(yield func(int) bool)
// from s` gives the clause to the type, of which `s` is no parameter.
func (p *parser) clauseOfDeclaration(signature int32, name int32, what string) bool {
	outer := p.tree.Nodes[signature]
	if outer.E != 0 || p.tree.ListLen(outer.B) != 1 {
		return true
	}
	result := p.tree.Nodes[p.tree.Nodes[p.tree.ListAt(outer.B, 0)].B]
	// The clause ends the type of the result where it ends a function type that is the
	// last thing written in it, however deep.
	chain := []Node{}
	sig := outer
	for typ := result; sig.E == 0; {
		if typ.Kind != NodeFuncType {
			return true
		}
		sig = p.tree.Nodes[typ.B]
		chain = append(chain, sig)
		if sig.E != 0 || sig.C != 0 || p.tree.ListLen(sig.B) != 1 {
			break
		}
		typ = p.tree.Nodes[p.tree.Nodes[p.tree.ListAt(sig.B, 0)].B]
	}
	if sig.E == 0 {
		return true
	}
	clause := p.tree.Nodes[sig.E]
	if clause.Span.End != result.Span.End {
		return true
	}
	// A clause that names a parameter of one of the function types is theirs.
	for i := 0; i < p.tree.ListLen(clause.A); i++ {
		named := p.tree.Name(p.tree.ListAt(clause.A, i))
		for _, inner := range chain {
			for j := 0; j < p.tree.ListLen(inner.A); j++ {
				group := p.tree.Nodes[p.tree.ListAt(inner.A, j)]
				for k := 0; k < p.tree.ListLen(group.A); k++ {
					if p.tree.Name(p.tree.ListAt(group.A, k)) == named {
						return true
					}
				}
			}
		}
	}
	typeSpan := source.Span{Start: result.Span.Start, End: clause.Span.Start}
	text := p.file.Text
	for typeSpan.End > typeSpan.Start && text[typeSpan.End-1] == ' ' {
		typeSpan.End--
	}
	written := "`" + p.file.Slice(clause.Span) + "`"
	declared := "`" + p.tree.Name(name) + "`"
	p.failParsed(diag.Diagnostic{
		Code:    diag.UnexpectedToken,
		Message: written + " is read as part of the result type, not of " + declared,
		Primary: diag.Label{Span: clause.Span, Text: "this clause ends the function type on its left, which has no such parameter"},
		Related: []diag.Label{{Span: typeSpan, Text: "the result of " + declared + " is this function type"}},
		Notes:   []string{"what follows a function type that is written out belongs to that type, as its result and its `! E` do; parentheses around the type end it"},
		Fixes:   []diag.Fix{{Span: source.Span{Start: result.Span.Start, End: clause.Span.End}, Replacement: "(" + p.file.Slice(typeSpan) + ") " + p.file.Slice(clause.Span), Text: "put the result in parentheses, so that the clause ends the signature of the " + what}},
	})
	return false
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
		Notes:   []string{"a mode says how the caller hands a value to the function, and a result goes the other way. A result that the caller may write to, where it is in a parameter, is declared with a clause: `func (t inout Table) At(i int) Row from t`"},
		Fixes:   []diag.Fix{{Span: source.Span{Start: word.Span.Start, End: after}, Replacement: "", Text: "remove `" + mode + "`"}},
	})
}

// paramEntry is what stands between two commas of a list of parameters or of results.
type paramEntry struct {
	name int32 // 0 when the entry is a type alone, or a name that waits for its type
	typ  int32
	flag uint32 // FlagVariadic, FlagInout or FlagSink, and FlagVar
	from int32  // the clause of a result, when it has one of its own
}

// Parameters    = "(" [ ParameterList [ "," ] ] ")" .
// ParameterList = ParameterDecl { "," ParameterDecl } [ "," "..." ] .
// ParameterDecl = [ IdentifierList [ Mode ] ] [ "..." ] Type .
//
// As in Go, either every parameter has a name or none has. A mode follows the names it
// applies to, so a parameter that has a mode has a name, which may be `_`: in
// `(sink Writer)` the word `sink` is the name of the parameter, as it is in Go. what is
// "parameter" or "result".
func (p *parser) parameters(what string) ([]int32, bool) {
	open := p.tok()
	p.advance()
	p.parens++
	entries := []paramEntry{}
	for p.tok().Kind != RightParen {
		if k := p.tok().Kind; k == LeftBrace || k == Semicolon || k == EOF {
			d := p.expected("`)`", "the "+what+" list is still open here")
			d.Related = []diag.Label{{Span: open.Span, Text: "the " + what + " list starts here"}}
			p.fail(d)
			p.abandon(open)
			return []int32{}, false
		}
		e := paramEntry{}
		if p.tok().Kind == Ident && p.peek().Kind == Var && what == "parameter" {
			p.advance()
			p.varAlone()
			return []int32{}, false
		}
		if what == "parameter" && (p.modeFirst(p.pos, 1) || p.sharedFirst() || p.sharedMode()) {
			return []int32{}, false
		}
		if what == "result" && p.clauseInFront(entries) {
			return []int32{}, false
		}
		// `mutating func(...)` and `once func(...)` are types: the word in front of `func`
		// is no name. In front of another such word it is one, as in `once mutating func()`.
		marked := p.startsMarkedFunc() && p.peek().Kind == Func
		if !marked && (what != "result" || !p.typeWithClause()) && p.nameWithType() {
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
			dots := p.tok()
			p.advance()
			last := p.tok().Kind == RightParen || p.tok().Kind == Comma && p.peek().Kind == RightParen
			if last && what == "parameter" && p.hasName && !p.ofC {
				p.dotsWithoutType(dots.Span, e.name)
				return []int32{}, false
			}
			if p.tok().Kind == Comma && !last && what == "parameter" && (p.ofC || !p.hasName) {
				p.fail(diag.Diagnostic{
					Code:    diag.UnexpectedToken,
					Message: "the `...` of a function of C ends its parameters",
					Primary: diag.Label{Span: dots.Span, Text: "more stands behind this"},
					Notes:   []string{"a function of C finds the arguments of `...` behind those that it names, so nothing can follow them"},
					Help:    []string{"write `...` once, at the end"},
				})
				return []int32{}, false
			}
			if (last || p.tok().Kind == Comma) && what == "result" {
				p.fail(diag.Diagnostic{
					Code:    diag.UnexpectedToken,
					Message: "`...` without a type stands behind parameters, and not in a list of results",
					Primary: diag.Label{Span: dots.Span, Text: "a function returns the number of values that it is declared with"},
				})
				return []int32{}, false
			}
			if last && what == "parameter" {
				if !p.dotsAlone(dots, e, len(entries)) {
					return []int32{}, false
				}
				if p.tok().Kind == Comma {
					p.advance()
				}
				p.dots = true
				break
			}
		}
		typ, ok := p.parseType()
		if !ok {
			return []int32{}, false
		}
		e.typ = typ
		if what == "parameter" && p.clauseAt(p.pos) {
			p.clauseOfParameter(e)
			return []int32{}, false
		}
		if what == "result" && p.isWord(p.tok(), "from") {
			from, ok := p.fromClause(false)
			if !ok {
				return []int32{}, false
			}
			e.from = from
		}
		entries = append(entries, e)
		if !p.separator(open, what+" list", what, RightParen) {
			return []int32{}, false
		}
	}
	p.advance()
	p.parens--
	p.sharedTypes(entries, what == "result")

	named := int32(0)
	for _, e := range entries {
		if e.name != 0 && named == 0 {
			named = e.name
		}
	}
	list := []int32{}
	if named == 0 {
		for _, e := range entries {
			span := p.tree.Nodes[e.typ].Span
			if e.from != 0 {
				span.End = p.tree.Nodes[e.from].Span.End
			}
			list = append(list, p.add(Node{Kind: NodeParam, Flag: e.flag, Span: span, A: p.addList([]int32{}), B: e.typ, C: e.from}))
		}
		return list, true
	}
	if what == "parameter" && p.modeWithoutName(entries) {
		return []int32{}, false
	}
	waiting := []int32{}
	for _, e := range entries {
		if e.name == 0 {
			if p.tree.Nodes[e.typ].Kind != NodeIdent || e.flag != 0 || e.from != 0 {
				p.mixedParameters(what, e.typ, named)
				return []int32{}, false
			}
			waiting = append(waiting, e.typ)
			continue
		}
		waiting = append(waiting, e.name)
		span := source.Span{Start: p.start(waiting[0]), End: p.tree.Nodes[e.typ].Span.End}
		if e.from != 0 {
			span.End = p.tree.Nodes[e.from].Span.End
		}
		list = append(list, p.add(Node{Kind: NodeParam, Flag: e.flag, Span: span, A: p.addList(waiting), B: e.typ, C: e.from}))
		waiting = []int32{}
	}
	if len(waiting) > 0 {
		p.mixedParameters(what, waiting[0], named)
		return []int32{}, false
	}
	return list, true
}

// dotsAlone looks at `...` without a type at the end of a list of parameters: C writes it so in the signature of
// a function that takes any number of arguments. It belongs to a function of C, which is one that is declared
// with `extern`, or a function type, of which the checker says whether it is the one of a `c.Func`.
func (p *parser) dotsAlone(dots Token, e paramEntry, before int) bool {
	switch {
	case e.name != 0:
		p.fail(diag.Diagnostic{
			Code:    diag.UnexpectedToken,
			Message: "the `...` of a function of C has no name",
			Primary: diag.Label{Span: source.Span{Start: p.start(e.name), End: dots.Span.End}, Text: "nothing in comeback reads these arguments, so nothing names them"},
			Fixes:   []diag.Fix{{Span: source.Span{Start: p.start(e.name), End: dots.Span.Start}, Replacement: "", Text: "remove the name"}},
		})
		return false
	case before == 0:
		p.fail(diag.Diagnostic{
			Code:    diag.UnexpectedToken,
			Message: "a function of C has a parameter before `...`",
			Primary: diag.Label{Span: dots.Span, Text: "`...` stands behind at least one parameter"},
			Notes:   []string{"the arguments that follow have no types in C: the function finds out from those before them how many there are, and what they are"},
		})
		return false
	}
	return true
}

// dotsWithoutType reports `...` alone at the end of the parameters of a function of comeback, or behind the name of
// one of them, which is 0 where there is none.
func (p *parser) dotsWithoutType(dots source.Span, name int32) {
	d := diag.Diagnostic{
		Code:    diag.UnexpectedToken,
		Message: "a function of comeback cannot take arguments that nothing names",
		Primary: diag.Label{Span: dots, Text: "`...` without a type belongs to a function of C"},
		Notes:   []string{"a function of C reads such arguments as what it takes them for; in comeback they have one type, and arrive as a slice"},
		Help:    []string{"name the parameter and the type of the arguments, as in `rest ...int`"},
	}
	if name != 0 {
		text := p.file.Slice(p.tree.Nodes[name].Span)
		d.Message = "nothing says of what type the arguments in `" + text + "` are"
		d.Primary.Text = "a type stands behind `...`"
		d.Notes = []string{"the arguments have one type, and arrive as a slice of it"}
		d.Help = []string{"name the type, as in `" + text + " ...int`"}
	}
	p.fail(d)
}

// modeWithoutName reports a list such as `(Handle[T], inout T)`, where some parameters are
// types alone and a mode stands where a name does.
func (p *parser) modeWithoutName(entries []paramEntry) bool {
	at, last, bare, named := -1, entries[len(entries)-1], false, false
	for i, e := range entries {
		switch {
		case e.name == 0:
			bare = bare || e.flag != 0 || p.tree.Nodes[e.typ].Kind != NodeIdent
		case e.flag == 0:
			word := p.file.Slice(p.tree.Nodes[e.name].Span)
			if word != "inout" && word != "sink" {
				named = true
			} else if at < 0 {
				at = i
			}
		default:
			named = true
		}
	}
	// In `(src []byte, sink []byte, n)` every parameter has a name, and one has no type.
	if at < 0 || !bare && (last.name != 0 || named) {
		return false
	}
	p.tree.Broken = true
	if p.quiet {
		return true
	}
	p.quiet = true
	list, whole := "", source.Span{Start: p.start(entries[0].typ), End: p.tree.Nodes[last.typ].Span.End}
	for i, e := range entries {
		from := p.start(e.typ)
		if e.name != 0 {
			from = p.start(e.name)
		}
		if i == 0 {
			whole.Start = from
		} else {
			list += ", "
		}
		word := p.file.Slice(source.Span{Start: from, End: p.tree.Nodes[e.typ].Span.End})
		if e.name == 0 || i == at || e.flag == 0 && (strings.HasPrefix(word, "inout ") || strings.HasPrefix(word, "sink ")) {
			list += "_ "
		}
		list += word
	}
	name := entries[at].name
	word := p.file.Slice(p.tree.Nodes[name].Span)
	p.diags = append(p.diags, diag.Diagnostic{
		Code:    diag.ModeAsName,
		Message: "`" + word + "` is the name of this parameter, not its mode",
		Primary: diag.Label{Span: p.tree.Nodes[name].Span, Text: "read as a name: a mode follows the name it applies to"},
		Notes: []string{
			"a mode stands after the name of its parameter, as in `dst " + word + " []byte`, so that a parameter that Go code names `" + word + "` keeps its meaning",
			"where one parameter of a list has a name, all of them have one",
		},
		Fixes: []diag.Fix{{Span: whole, Replacement: list, Text: "give each parameter a name, `_` where none is needed, and `" + word + "` is a mode"}},
	})
	return true
}

// MarkOf takes the text of a function type with a word before `func` apart: the word, and the
// type from `func` on. The blanks and comments between the two are left out.
func MarkOf(text string) (word string, plain string) {
	end := strings.IndexAny(text, " \t\r\n/")
	if end < 0 {
		return text, ""
	}
	word, plain = text[:end], text[end:]
	for {
		plain = strings.TrimLeft(plain, " \t\r\n")
		until := ""
		switch {
		case strings.HasPrefix(plain, "/*"):
			until = "*/"
		case strings.HasPrefix(plain, "//"):
			until = "\n"
		default:
			return word, plain
		}
		at := strings.Index(plain[2:], until)
		if at < 0 {
			return word, ""
		}
		plain = plain[2+at+len(until):]
	}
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
	if n := p.tree.Nodes[bare]; n.Kind == NodeFuncType && n.Flag&(FlagMutating|FlagOnce) != 0 {
		// `(a int, once func() int)`: a name in Go, and the mark of the type here.
		word, plain := MarkOf(p.file.Slice(n.Span))
		text := word + " " + plain
		d.Primary.Text = "this is a type alone: `" + word + "` belongs to it"
		d.Notes = []string{"in front of `func`, `" + word + "` is a word of the language, so `" + text + "` is a type, and this " + what + " has no name"}
		d.Help = []string{"give the " + what + " another name, as in `f " + plain + "`"}
		if word == "once" && what == "parameter" {
			d.Help = append(d.Help, "with the word, as in `f "+text+"`, it is a function that is called at most once")
		}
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

// ExternDecl = "extern" [ "blocking" ] "func" identifier Signature [ Block ] .
//
// A function of C, whose name is its symbol, or with a body one that C calls. It has no
// receiver. `blocking` says that a call of the function of C may wait, so that another thread
// runs what the program has to do meanwhile. It stands before no function that has a body.
func (p *parser) externDecl() (int32, bool) {
	word := p.tok()
	start := word.Span.Start
	p.mark(ClassContextual)
	p.advance()
	flags, waits := FlagExtern, source.Span{}
	if p.isWord(p.tok(), "blocking") {
		waits = p.tok().Span
		flags |= FlagBlocking
		p.mark(ClassContextual)
		p.advance()
		if p.tok().Kind != Func {
			d := p.expected("`func`", "`extern blocking` declares a function of C, as in `extern blocking func pause() c.int`")
			if p.tok().Kind == Ident && p.peek().Kind == LeftParen {
				at := p.tok().Span.Start
				d.Fixes = []diag.Fix{{Span: source.Span{Start: at, End: at}, Replacement: "func ", Text: "write `func` in front of the name"}}
			}
			p.fail(d)
			return 0, false
		}
	}
	keyword := p.tok()
	p.advance()
	example := "extern func getpid() c.int"
	if p.tok().Kind == LeftParen {
		d := diag.Diagnostic{
			Code:    diag.BadExtern,
			Message: "an `extern` function has no receiver",
			Primary: diag.Label{Span: p.group(), Text: "a function of C is not a method of a type"},
			Related: []diag.Label{{Span: word.Span, Text: "`extern` declares a function that is written in C"}},
			Help:    []string{"declare the C function by its own name, as in `" + example + "`, and write the method as a function of comeback that calls it"},
		}
		if p.bodyAhead() {
			d.Primary.Text = "C calls a function by its address, and has no value for a receiver"
			d.Related[0].Text = "with `extern` and a body, this is a function that C calls"
			d.Help = []string{"take the value as C passes it, through a pointer among the parameters, and call the method in the body"}
		}
		p.fail(d)
		return 0, false
	}
	if tok := p.tok(); tok.Kind.IsKeyword() && p.peek().Kind == LeftParen {
		// The name of the function is its name in C, so the usual advice, to choose
		// another name, would declare another function. A directive says which one is meant.
		text := tok.Kind.String()
		free := "c" + string(text[0]-'a'+'A') + text[1:]
		d := diag.Diagnostic{
			Code:    diag.UnexpectedToken,
			Message: "a function of C named `" + text + "` needs another name in comeback",
			Primary: diag.Label{Span: tok.Span, Text: "`" + text + "` is a keyword of comeback"},
			Related: []diag.Label{{Span: word.Span, Text: "`extern` declares a function under the name it has in C"}},
			Notes:   []string{"the directive `//cb:symbol " + text + "`, on the line above, says which function of C is meant; the name in the declaration is then free"},
		}
		if p.symbolAbove(start) {
			d.Fixes = []diag.Fix{{Span: tok.Span, Replacement: free, Text: "give the function a name that comeback can write"}}
		} else {
			words := p.file.Slice(source.Span{Start: start, End: tok.Span.Start}) // `extern func ` or `extern blocking func `
			d.Fixes = []diag.Fix{{Span: source.Span{Start: start, End: tok.Span.End}, Replacement: "//cb:symbol " + text + "\n" + words + free, Text: "name the function of C in a directive, and give the function another name"}}
		}
		p.fail(d)
		return 0, false
	}
	if p.tok().Kind != Ident {
		p.nameExpected(keyword, "function", example)
		return 0, false
	}
	name := p.ident()
	text := p.tree.Name(name)
	if p.tok().Kind == LeftBracket {
		d := diag.Diagnostic{
			Code:    diag.BadExtern,
			Message: "`extern` function `" + text + "` has type parameters",
			Primary: diag.Label{Span: p.group(), Text: "a function of C takes the types its declaration names"},
			Related: []diag.Label{{Span: word.Span, Text: "`extern` declares a function that is written in C"}},
			Help:    []string{"declare the C function with the types it has in C, and write the function with type parameters in comeback, around a call of it"},
		}
		if p.bodyAhead() {
			d.Primary.Text = "C calls one function at one address, with the types that it passes"
			d.Related[0].Text = "with `extern` and a body, this is a function that C calls"
			d.Help = []string{"write one such function for each type that C passes, and have it call a function with type parameters"}
		}
		p.fail(d)
		return 0, false
	}
	if p.tok().Kind != LeftParen {
		d := p.expected("`(`", "a function name is followed by its parameter list")
		if text == "blocking" && p.tok().Kind == Ident && p.peek().Kind == LeftParen {
			d = p.expected("`(`", "`blocking` stands before `func`")
			d.Fixes = []diag.Fix{{Span: source.Span{Start: keyword.Span.Start, End: p.tok().Span.Start}, Replacement: "blocking func ", Text: "write `blocking` between `extern` and `func`"}}
		}
		p.fail(d)
		return 0, false
	}
	p.ofC = true
	signature, _, ok := p.signature()
	p.ofC = false
	if !ok {
		return 0, false
	}
	if p.tok().Kind != LeftBrace && !(lineEnd(p.tok()) && p.peek().Kind == LeftBrace) {
		return p.add(Node{Kind: NodeFuncDecl, Flag: flags, Span: p.span(start), A: name, B: signature}), true
	}
	// With a body it is a function of comeback, which C calls.
	if flags&FlagBlocking != 0 {
		p.diags = append(p.diags, diag.Diagnostic{
			Code:    diag.BadExtern,
			Message: "`" + text + "` has a body, and is declared `blocking`",
			Primary: diag.Label{Span: waits, Text: "this says that a function of C may wait when the program calls it"},
			Related: []diag.Label{{Span: p.tok().Span, Text: "with a body, `" + text + "` is a function of the program that C calls"}},
			Notes:   []string{"a function that C calls may wait for a channel or a lock as it is: another thread runs the other goroutines meanwhile"},
			Fixes:   []diag.Fix{{Span: source.Span{Start: waits.Start, End: keyword.Span.Start}, Replacement: "", Text: "leave `blocking` out"}},
		})
		flags = FlagExtern
	}
	if !p.openBrace(start, "a function body", "the signature", "declaration") {
		return 0, false
	}
	outer := p.noResult
	p.noResult = p.returnsNothing(signature)
	body := p.block()
	p.noResult = outer
	return p.add(Node{Kind: NodeFuncDecl, Flag: flags, Span: p.span(start), A: name, B: signature, C: body}), true
}

// bodyAhead reports whether the line that is being read ends with the brace of a body, or with
// a body as a whole.
func (p *parser) bodyAhead() bool {
	last := p.tok()
	for i := 1; !lineEnd(last) && last.Kind != EOF; i++ {
		next := p.peekAt(i)
		if lineEnd(next) || next.Kind == EOF || p.file.LineOf(next.Span.Start) != p.file.LineOf(last.Span.Start) {
			break
		}
		last = next
	}
	return last.Kind == LeftBrace || last.Kind == RightBrace
}

// symbolAbove reports whether the line above a declaration that starts at an offset is a
// `//cb:symbol` directive.
func (p *parser) symbolAbove(start int) bool {
	text := p.file.Text
	end := start
	for end > 0 && text[end-1] != '\n' {
		end--
	}
	if end == 0 {
		return false
	}
	from := end - 1
	for from > 0 && text[from-1] != '\n' {
		from--
	}
	return hasPrefix(trimBlanks(text[from:end-1]), "//cb:symbol")
}

// ---- Directives

// knownDirectives lists the directives this version of cb knows, by what follows
// `//cb:`. A program writes the first three. The last is for the packages that come with cb: it says
// that a goroutine is not asked for its turn inside a function.
//
//	build condition   the file is built for the targets that the condition holds for
//	link name...      the program is linked with these libraries of C
//	symbol name       the `extern` function is the function of C of that name
var knownDirectives = []string{"build", "link", "symbol", "nopreempt"}

// heldDirectives lists the ones that only the package `runtime` may write, which cb
// holds. They are tools of the compiler and no part of the language: in a file of a
// program each is a directive that cb does not know, and no message names them.
//
//	support name   the `extern` function is the routine of the runtime's IR of that name
//	unwinds        the `extern` function does not return, and unwinds the stack
//	nopanic        cb has to be able to show that no panic leaves the function
//	starts         the function starts goroutines for the one that calls it, as `go` does
//	waits          a goroutine that calls the function may wait there: reports name the call
var heldDirectives = []string{"support", "unwinds", "nopanic", "starts", "waits"}

// directives finds the directives of the file that was just parsed and ties each to
// the declaration it stands above.
//
// A directive is a line comment that starts with `//cb:`, with no space, on a line of
// its own. It stands in the lines directly above a top level declaration, or above one
// import of a group: between it and what it is about there are only other directives. Comments are no tokens, so the
// text between the tokens is read again here.
func (p *parser) directives(decls []int32) {
	text := p.file.Text
	starts := map[int]int32{}
	for _, decl := range decls {
		n := p.tree.Nodes[decl]
		starts[n.Span.Start] = decl
		if n.Kind == NodeImportDecl && n.Flag&FlagGrouped != 0 {
			for i := 0; i < p.tree.ListLen(n.A); i++ {
				spec := p.tree.ListAt(n.A, i)
				starts[p.tree.Nodes[spec].Span.Start] = spec
			}
		}
	}
	from := p.file.Part(p.toks[0].Span.Start).Start
	for _, tok := range p.toks {
		if tok.Kind != EOF && tok.Span.End == tok.Span.Start {
			continue
		}
		for _, c := range comments(text, from, tok.Span.Start, []Classified{}) {
			if hasPrefix(text[c.Span.Start:c.Span.End], "//cb:") {
				p.directive(c.Span, tok, starts)
			} else if hasPrefix(text[c.Span.Start:c.Span.End], goBuildPrefix) {
				p.goBuildLine(c.Span)
			}
		}
		from = tok.Span.End
	}
}

func hasPrefix(text string, prefix string) bool {
	return len(text) >= len(prefix) && text[:len(prefix)] == prefix
}

// directive checks one directive and records it. next is the first token after it.
func (p *parser) directive(span source.Span, next Token, starts map[int]int32) {
	text := p.file.Text
	end := span.Start + len("//cb:")
	for end < span.End && text[end] != ' ' && text[end] != '\t' {
		end++
	}
	name := text[span.Start+len("//cb:") : end]
	nameSpan := source.Span{Start: span.Start + len("//cb:"), End: end}
	shown := "`//cb:" + name + "`"
	remove := p.withoutLine(span, "remove the directive")
	alone := len(remove) > 0
	known := false
	for _, k := range knownDirectives {
		known = known || k == name
	}
	ours := p.file.Part(span.Start).Held
	held := ours && oneOf(name, heldDirectives)
	known = known || held
	if !known {
		d := diag.Diagnostic{
			Code:    diag.UnknownDirective,
			Message: "unknown directive " + shown,
			Primary: diag.Label{Span: span, Text: "this version of cb knows no directive of this name"},
			Notes:   []string{"a line comment that starts with `//cb:` is a directive: a word to the compiler about what stands below it"},
		}
		if near, ok := nearDirective(name, p.fitting(span, next, starts, ours)); ok {
			d.Primary.Span = nameSpan
			d.Fixes = []diag.Fix{{Span: nameSpan, Replacement: near, Text: "write `//cb:" + near + "`"}}
		} else {
			d.Help = []string{"a program writes `//cb:build` above the `package` clause, `//cb:link` above an import, and `//cb:symbol` above an `extern` function; a comment that is no directive has a space after `//`"}
		}
		p.directiveFailed(d)
		return
	}
	if name == "build" {
		p.buildLine(span, next, remove)
		return
	}
	if name == "nopreempt" && !ours {
		d := diag.Diagnostic{
			Code:    diag.DirectiveMisused,
			Message: shown + " is for the packages that come with cb",
			Primary: diag.Label{Span: span, Text: "no function of a program is marked with this"},
			Notes:   []string{"it says that a goroutine is not asked for its turn inside a function; goroutines on other threads run on all the while, so the function would have nothing to itself that it does not have without the mark"},
			Fixes:   remove,
		}
		if len(remove) == 0 {
			d.Help = []string{"take the directive out; a comment that is no directive has a space after `//`"}
		}
		p.directiveFailed(d)
		return
	}
	// The lines between the directive and the token after it hold only directives.
	direct := alone
	for _, c := range comments(text, span.End, next.Span.Start, []Classified{}) {
		direct = direct && hasPrefix(text[c.Span.Start:c.Span.End], "//cb:")
	}
	newlines := 0
	for i := span.End; i < next.Span.Start; i++ {
		switch text[i] {
		case '\n':
			newlines++
			direct = direct && newlines < 2
		case ' ', '\t', '\r':
		default:
			newlines = 0
		}
	}
	decl, found := starts[next.Span.Start]
	if direct && !found && p.unread(next, starts) {
		return
	}
	if !direct || !found || next.Kind == EOF {
		d := diag.Diagnostic{
			Code:    diag.MisplacedDirective,
			Message: "the directive " + shown + " stands above no declaration",
			Primary: diag.Label{Span: span, Text: "a directive applies to the declaration directly below it"},
			Notes:   []string{"a directive stands on a line of its own, in the lines directly above a declaration at the top level of a file, after the doc comment of that declaration"},
			Help:    []string{"move it to the line directly above the function it is meant for; a comment that is no directive has a space after `//`"},
		}
		if name == "link" {
			d.Message = "the directive " + shown + " stands above no import"
			d.Primary.Text = "a library is named directly above the import of `c`"
			d.Notes = []string{"a directive stands on a line of its own, directly above what it is about, also inside of the parentheses of an `import (`"}
			d.Help = []string{"move it to the line directly above the import of what the library holds; a comment that is no directive has a space after `//`"}
		}
		if found && next.Kind != EOF {
			d.Related = []diag.Label{{Span: next.Span, Text: "the next declaration starts here, and other lines stand in between"}}
		}
		p.directiveFailed(d)
		return
	}
	node := p.tree.Nodes[decl]
	extern := node.Kind == NodeFuncDecl && node.Flag&FlagExtern != 0 && node.C == 0
	if name == "link" || name == "symbol" {
		p.namesOfC(Directive{Span: span, Name: name, Decl: decl}, next, remove)
		return
	}
	if held && extern != (name == "nopanic" || name == "starts" || name == "waits") {
		p.heldDirective(span, name, end, decl)
		return
	}
	applies := node.Kind == NodeFuncDecl && !extern
	if !applies {
		what := p.kindOf(decl)
		if extern {
			what = "an `extern` function, which has no body"
		}
		p.directiveFailed(diag.Diagnostic{
			Code:    diag.DirectiveMisused,
			Message: shown + " applies to a function or a method with a body",
			Primary: diag.Label{Span: span, Text: "this directive says that a function is no preemption point"},
			Related: []diag.Label{{Span: next.Span, Text: "this is " + what}},
			Fixes:   remove,
		})
		return
	}
	if end < span.End && !p.blank(end, span.End) {
		p.directiveFailed(diag.Diagnostic{
			Code:    diag.DirectiveMisused,
			Message: shown + " takes nothing after its name",
			Primary: diag.Label{Span: source.Span{Start: end + 1, End: span.End}, Text: "the directive ends before this"},
			Fixes:   []diag.Fix{{Span: source.Span{Start: end, End: span.End}, Replacement: "", Text: "remove what follows the name"}},
		})
		return
	}
	for _, other := range p.tree.Directives {
		if other.Decl == decl && other.Name == name {
			p.directiveFailed(diag.Diagnostic{
				Code:    diag.DirectiveMisused,
				Message: shown + " is written twice above one function",
				Primary: diag.Label{Span: span, Text: "the second one says nothing new"},
				Related: []diag.Label{{Span: other.Span, Text: "the first one"}},
				Fixes:   remove,
			})
			return
		}
	}
	p.tree.Directives = append(p.tree.Directives, Directive{Span: span, Name: name, Decl: decl})
}

// unread reports whether a token starts something that could not be read as a declaration, and that a
// message is about: a directive above it stands where it should.
func (p *parser) unread(next Token, starts map[int]int32) bool {
	for _, d := range p.diags {
		inside := d.Primary.Span.Start >= next.Span.Start
		for at := next.Span.Start; inside && at <= d.Primary.Span.Start; at++ {
			_, another := starts[at]
			inside = !another
		}
		if inside {
			return true
		}
	}
	return false
}

// kindOf says in words what a declaration is, for a directive that stands above it and does not
// apply to it.
func (p *parser) kindOf(decl int32) string {
	node := p.tree.Nodes[decl]
	switch node.Kind {
	case NodeFuncDecl:
		switch {
		case node.Flag&FlagExtern != 0:
			return "an `extern` function"
		case node.D != 0:
			return "a method"
		}
		return "a function with a body"
	case NodeTypeDecl:
		return "a type declaration"
	case NodeVarDecl:
		return "a variable declaration"
	case NodeConstDecl:
		return "a constant declaration"
	case NodeImportDecl:
		if node.Flag&FlagGrouped != 0 {
			return "a group of imports"
		}
		return "an import"
	case NodeImportSpec:
		return "an import"
	}
	return "a declaration of another kind"
}

// fitting returns the directives that could stand where one with an unknown name stands: a fix that
// wrote another one would lead to another error.
func (p *parser) fitting(span source.Span, next Token, starts map[int]int32, ours bool) []string {
	if atHead(p.file.Text, p.file.Part(span.Start).Start, span.Start) == span.Start {
		return []string{"build"}
	}
	names := []string{}
	if ours {
		names = append(names, "nopreempt")
	}
	decl, found := starts[next.Span.Start]
	if !found || next.Kind == EOF {
		return names
	}
	switch node := p.tree.Nodes[decl]; {
	case node.Kind == NodeImportDecl || node.Kind == NodeImportSpec:
		names = append(names, "link")
	case node.Kind == NodeFuncDecl && node.Flag&FlagExtern != 0:
		names = append(names, "symbol")
	}
	return names
}

// Words returns the parts of what stands behind the name of a directive, which blanks keep apart,
// with the place of each.
func (d Directive) Words(file source.File) ([]string, []source.Span) {
	words, spans := []string{}, []source.Span{}
	at := d.Span.Start + len("//cb:") + len(d.Name)
	for at < d.Span.End {
		if blank := file.Text[at] == ' ' || file.Text[at] == '\t' || file.Text[at] == '\r'; blank {
			at++
			continue
		}
		start := at
		for at < d.Span.End && file.Text[at] != ' ' && file.Text[at] != '\t' && file.Text[at] != '\r' {
			at++
		}
		words = append(words, file.Text[start:at])
		spans = append(spans, source.Span{Start: start, End: at})
	}
	return words, spans
}

// namesOfC checks and records a directive that names something of C: `//cb:link` the libraries that
// the program is linked with, above the import of `c` or of a header, and `//cb:symbol` the function
// that an `extern` function is.
func (p *parser) namesOfC(d Directive, next Token, remove []diag.Fix) {
	shown := "`//cb:" + d.Name + "`"
	node := p.tree.Nodes[d.Decl]
	link := d.Name == "link"
	applies := !link && node.Kind == NodeFuncDecl && node.Flag&FlagExtern != 0
	what := "this is " + p.kindOf(d.Decl)
	if link && node.Kind == NodeImportDecl && node.Flag&FlagGrouped == 0 && p.tree.ListLen(node.A) == 1 {
		d.Decl = p.tree.ListAt(node.A, 0)
		node = p.tree.Nodes[d.Decl]
	}
	if link && node.Kind == NodeImportSpec {
		path := p.file.Slice(p.tree.Nodes[node.B].Span)
		applies = path == "\"c\"" || path == "`c`" || len(path) > 4 && path[len(path)-3:len(path)-1] == ".h"
		what = "this imports a package of comeback"
	}
	if !applies {
		out := diag.Diagnostic{
			Code:    diag.DirectiveMisused,
			Message: shown + " applies to an `extern` function",
			Primary: diag.Label{Span: d.Span, Text: "this directive says which function of C a function is"},
			Related: []diag.Label{{Span: next.Span, Text: what}},
			Fixes:   remove,
		}
		if link {
			out.Message = shown + " applies to the import of `c`"
			out.Primary.Text = "this directive names a library of C that the program is linked with"
			if node.Kind == NodeImportDecl {
				out.Fixes = []diag.Fix{}
				out.Help = []string{"move it into the parentheses, to the line directly above the import of what the library holds"}
			}
		}
		p.directiveFailed(out)
		return
	}
	words, spans := d.Words(p.file)
	if len(words) == 0 {
		out := diag.Diagnostic{
			Code:    diag.DirectiveMisused,
			Message: shown + " names no function of C",
			Primary: diag.Label{Span: d.Span, Text: "the name of the function in C is missing"},
			Help:    []string{"write the name that the C header declares behind the directive, as in `//cb:symbol select`"},
		}
		if link {
			out.Message = shown + " names no library"
			out.Primary.Text = "the name of the library is missing"
			out.Help = []string{"write its name behind the directive, without the `lib` in front and the ending, as in `//cb:link sqlite3` for `libsqlite3.so`"}
		}
		p.directiveFailed(out)
		return
	}
	if !link && len(words) > 1 {
		p.directiveFailed(diag.Diagnostic{
			Code:    diag.DirectiveMisused,
			Message: shown + " takes one name",
			Primary: diag.Label{Span: source.Span{Start: spans[1].Start, End: spans[len(spans)-1].End}, Text: "the directive ends before this"},
			Fixes:   []diag.Fix{{Span: source.Span{Start: spans[0].End, End: d.Span.End}, Replacement: "", Text: "remove what follows the name"}},
		})
		return
	}
	for i, word := range words {
		wrong := ""
		out := diag.Diagnostic{Code: diag.DirectiveMisused, Primary: diag.Label{Span: spans[i]}}
		if link {
			wrong = p.wrongLibrary(word, &out)
			for k := 0; k < i && wrong == ""; k++ {
				if words[k] == word {
					wrong = "the library `" + word + "` is named twice"
					out.Primary.Text = "the second one says nothing new"
					out.Related = []diag.Label{{Span: spans[k], Text: "the first one"}}
					out.Fixes = []diag.Fix{{Span: source.Span{Start: spans[i-1].End, End: spans[i].End}, Replacement: "", Text: "remove the second one"}}
				}
			}
		} else if !IsNameOfC(word) {
			wrong = "`" + word + "` is no name of a function of C"
			out.Primary.Text = "a name of C has letters, digits, `_` and `$`, and starts with no digit"
			out.Help = []string{"write the name as the C header has it, as in `//cb:symbol select`"}
		}
		if wrong != "" {
			out.Message = wrong
			p.directiveFailed(out)
			return
		}
		if i > 0 {
			d.Arg += " "
		}
		d.Arg += word
	}
	for _, other := range p.tree.Directives {
		if other.Decl != d.Decl || other.Name != d.Name {
			continue
		}
		out := diag.Diagnostic{
			Code:    diag.DirectiveMisused,
			Message: shown + " is written twice above one function",
			Primary: diag.Label{Span: d.Span, Text: "a function is one function of C"},
			Related: []diag.Label{{Span: other.Span, Text: "the first one"}},
			Fixes:   remove,
		}
		if link {
			out.Message = shown + " is written twice above one import"
			out.Primary.Text = "the libraries of an import stand in one line"
			out.Fixes = []diag.Fix{}
			out.Help = []string{"write all of them behind one directive: `//cb:link " + other.Arg + " " + d.Arg + "`"}
		}
		p.directiveFailed(out)
		return
	}
	p.tree.Directives = append(p.tree.Directives, d)
}

// wrongLibrary says what is wrong with the name of a library, or "", and fills in the rest of the
// message. A name is all that a program can say: a flag of the linker or a path in its source could
// make the build do what the one who builds did not ask for.
func (p *parser) wrongLibrary(word string, d *diag.Diagnostic) string {
	name := word
	if hasPrefix(name, "-l") {
		name = name[2:]
	}
	stem := name
	for _, ending := range []string{".a", ".so", ".dylib", ".tbd"} {
		at := indexOf(stem, ending)
		if at > 3 && hasPrefix(stem, "lib") && (at+len(ending) == len(stem) || ending == ".so" && stem[at+len(ending)] == '.') {
			stem = stem[3:at]
		}
	}
	switch {
	case stem != word && isLibraryName(stem):
		d.Primary.Text = "the linker looks for `lib" + stem + "` with the ending of the system"
		d.Fixes = []diag.Fix{{Span: d.Primary.Span, Replacement: stem, Text: "write the name alone"}}
		if hasPrefix(word, "-l") {
			d.Primary.Text = "the flag of the linker is written by cb"
		}
		return "a library is named without `lib` in front and without its ending"
	case hasPrefix(word, "-"):
		d.Primary.Text = "this is a flag of the linker"
		d.Notes = []string{"a program names the libraries that it needs, and nothing else about its linking: a flag could have the linker read or write any file of the machine that builds it"}
		return "`//cb:link` takes names of libraries, and no flags"
	case indexOf(word, "/") >= 0 || indexOf(word, "\\") >= 0:
		d.Primary.Text = "this is a path"
		d.Help = []string{"write the name of the library alone; the one who builds the program says in which folder it lies, with `cb build --c-lib=FOLDER`"}
		return "`//cb:link` takes the name of a library, and no path"
	case indexOf(word, ",") > 0:
		apart := ""
		for i := 0; i < len(word); i++ {
			switch {
			case word[i] != ',':
				apart += word[i : i+1]
			case i+1 < len(word):
				apart += " "
			}
		}
		d.Primary.Text = "the libraries of a line are kept apart by blanks"
		d.Fixes = []diag.Fix{{Span: d.Primary.Span, Replacement: apart, Text: "write a blank in place of the comma"}}
		return "`" + word + "` is no name of a library"
	case !isLibraryName(word):
		d.Primary.Text = "the name of a library has letters, digits and the characters `_`, `+`, `-` and `.`"
		return "`" + word + "` is no name of a library"
	}
	return ""
}

// isLibraryName reports whether a word can name a library behind the `-l` of a linker.
func isLibraryName(word string) bool {
	for i := 0; i < len(word); i++ {
		ch := word[i]
		plain := IsNameOfC(word[i:i+1]) || ch >= '0' && ch <= '9'
		if !plain && (i == 0 || ch != '+' && ch != '-' && ch != '.') {
			return false
		}
	}
	return word != ""
}

// IsNameOfC reports whether a word is an identifier of C.
func IsNameOfC(word string) bool {
	for i := 0; i < len(word); i++ {
		ch := word[i]
		if !(ch >= 'a' && ch <= 'z' || ch >= 'A' && ch <= 'Z' || ch == '_' || ch == '$' || i > 0 && ch >= '0' && ch <= '9') {
			return false
		}
	}
	return word != ""
}

// indexOf returns where a text holds another one first, or -1.
func indexOf(text string, part string) int {
	for i := 0; i+len(part) <= len(text); i++ {
		if text[i:i+len(part)] == part {
			return i
		}
	}
	return -1
}

// heldDirective records a directive of the package `runtime` on a declaration it applies
// to. What is wrong with one is a mistake in cb, which the tests of the package find, so
// the message is short.
func (p *parser) heldDirective(span source.Span, name string, end int, decl int32) {
	arg := trimBlanks(p.file.Text[end:span.End])
	if (arg != "") != (name == "support") {
		p.directiveFailed(diag.Diagnostic{
			Code:    diag.DirectiveMisused,
			Message: "`//cb:" + name + "` is written wrongly",
			Primary: diag.Label{Span: span, Text: "only `//cb:support` takes something after its name, and it takes one name"},
		})
		return
	}
	p.tree.Directives = append(p.tree.Directives, Directive{Span: span, Name: name, Arg: arg, Decl: decl})
}

// buildLine checks a `//cb:build` line: that it stands at the head of its file, once,
// and that its expression can be read and names only what is known. The loader reads
// the same line to tell whether the file is built, and reports nothing about it.
func (p *parser) buildLine(span source.Span, next Token, remove []diag.Fix) {
	text := p.file.Text
	part := p.file.Part(span.Start)
	lines := BuildLines(text, part.Start, part.Start+len(part.Text))
	at := -1
	for i, line := range lines {
		if line.Start == span.Start {
			at = i
		}
	}
	if at < 0 {
		d := diag.Diagnostic{
			Code:    diag.MisplacedDirective,
			Message: "the directive `//cb:build` does not stand at the head of its file",
			Primary: diag.Label{Span: span, Text: "a `//cb:build` line stands above the `package` clause"},
			Notes:   []string{"a `//cb:build` line says for which targets the whole file is built, so it comes first: only blank lines and line comments may stand above it"},
			Help:    []string{"move the line to the top of the file"},
		}
		// What stands above it, where that is the reason.
		first := atHead(text, part.Start, span.Start)
		switch {
		case first < span.Start && hasPrefix(text[first:], "/*"):
			stop := first + 2
			for stop < span.Start && !hasPrefix(text[stop:], "*/") && text[stop] != '\n' {
				stop++
			}
			if hasPrefix(text[stop:], "*/") {
				stop += 2
			}
			d.Related = []diag.Label{{Span: source.Span{Start: first, End: stop}, Text: "a block comment stands above it; a comment of lines that start with `//` may"}}
		case first < span.Start:
			stop := first
			for stop < span.Start && text[stop] != ' ' && text[stop] != '\t' && text[stop] != '\r' && text[stop] != '\n' {
				stop++
			}
			d.Related = []diag.Label{{Span: source.Span{Start: first, End: stop}, Text: "the file starts here"}}
		}
		p.directiveFailed(d)
		return
	}
	if at > 0 {
		prefix := len(buildPrefix)
		one := p.file.Slice(source.Span{Start: lines[0].Start + prefix, End: lines[0].End})
		two := p.file.Slice(source.Span{Start: span.Start + prefix, End: lines[at].End})
		p.directiveFailed(diag.Diagnostic{
			Code:    diag.DirectiveMisused,
			Message: "`//cb:build` is written twice in one file",
			Primary: diag.Label{Span: span, Text: "a file has one `//cb:build` line"},
			Related: []diag.Label{{Span: lines[0], Text: "the first one"}},
			Help:    []string{"say both in one line: `//cb:build (" + trimBlanks(one) + ") && (" + trimBlanks(two) + ")` where both must hold, with `||` where one is enough"},
			Fixes:   remove,
		})
		return
	}
	_, diags := ParseBuildLine(text, lines[at])
	for _, d := range diags {
		p.directiveFailed(d)
	}
}

// goBuildLine reports a `//go:build` line where a `//cb:build` line would count. Anywhere else it is
// a comment, in Go as well.
func (p *parser) goBuildLine(span source.Span) {
	text := p.file.Text
	part := p.file.Part(span.Start)
	from, to := part.Start, part.Start+len(part.Text)
	first, plain := false, false
	for i, line := range headLines(text, from, to, goBuildPrefix, true) {
		first = first || i == 0 && line.Start == span.Start
	}
	if !first {
		return
	}
	for _, line := range headLines(text, from, to, goBuildPrefix, false) {
		plain = plain || line.Start == span.Start
	}
	d := diag.Diagnostic{
		Code:    diag.UnknownDirective,
		Message: "`//go:build` is a directive of Go, and says nothing to cb",
		Primary: diag.Label{Span: span, Text: "the file would be built for every target"},
		Notes:   []string{"the line that says for which targets a file is built begins with `//cb:build` in comeback, and calls systems and processors by the names that Go has for them"},
	}
	word := source.Span{Start: span.Start, End: span.Start + len(goBuildPrefix)}
	_, wrong := ParseBuildLine(text, span) // the two prefixes have one length
	if ours := BuildLines(text, from, to); len(ours) > 0 {
		d.Primary.Text = "the file has a `//cb:build` line, which is the one that counts"
		d.Related = []diag.Label{{Span: ours[0], Text: "the line that cb reads"}}
		d.Fixes = p.withoutLine(span, "remove the line of Go")
	} else if len(wrong) > 0 {
		// A tag of a user's own, a version of Go: the line would be refused under its other name.
		if wrong[0].Code == diag.BuildLineName {
			d.Related = []diag.Label{{Span: wrong[0].Primary.Span, Text: "this names no system and no processor, and comeback has no such condition"}}
		}
		d.Help = wrong[0].Help
		if len(d.Help) == 0 {
			d.Help = []string{"say with systems and processors what the file is for, as in `//cb:build linux && amd64`; or remove the line where the file is for every target"}
		}
	} else if !plain {
		// Above ours nothing may stand but blank lines and line comments.
		end := span.End
		for end > span.Start && (text[end-1] == ' ' || text[end-1] == '\t' || text[end-1] == '\r') {
			end--
		}
		cut := span.Start
		for cut > from && (text[cut-1] == ' ' || text[cut-1] == '\t' || text[cut-1] == '\r' || text[cut-1] == '\n') {
			cut--
		}
		d.Fixes = []diag.Fix{{Span: source.Span{Start: from, End: end}, Replacement: buildPrefix + text[word.End:end] + "\n\n" + text[from:cut], Text: "write `//cb:build`, and above the block comment, where only blank lines and line comments may stand in front of it"}}
	} else {
		d.Fixes = []diag.Fix{{Span: word, Replacement: buildPrefix, Text: "write `//cb:build`"}}
	}
	p.directiveFailed(d)
}

// withoutLine returns the fix that takes out a comment with its line, where it stands alone on it.
func (p *parser) withoutLine(span source.Span, says string) []diag.Fix {
	text := p.file.Text
	from, to := span.Start, span.End
	for from > 0 && text[from-1] != '\n' {
		from--
	}
	if to < len(text) && text[to] == '\r' {
		to++
	}
	if to < len(text) && text[to] == '\n' {
		to++
	}
	if !p.blank(from, span.Start) {
		return []diag.Fix{}
	}
	return []diag.Fix{{Span: source.Span{Start: from, End: to}, Replacement: "", Text: says}}
}

func trimBlanks(text string) string {
	from, to := 0, len(text)
	for from < to && (text[from] == ' ' || text[from] == '\t') {
		from++
	}
	for to > from && (text[to-1] == ' ' || text[to-1] == '\t') {
		to--
	}
	return text[from:to]
}

// directiveFailed reports a mistake in a directive. The file is parsed by then, so the
// message is added whatever the parser last said.
func (p *parser) directiveFailed(d diag.Diagnostic) {
	p.tree.Broken = true
	p.diags = append(p.diags, d)
}

// nearDirective returns the one of some directives that a name most likely stands for, when one is
// at most two letters away.
func nearDirective(name string, among []string) (string, bool) {
	best := ""
	least := 3
	for _, k := range among {
		if d := editDistance(name, k); d < least {
			best, least = k, d
		}
	}
	return best, best != ""
}

// editDistance is the number of letters to insert, remove or replace to turn a into b.
func editDistance(a string, b string) int {
	row := []int{}
	for j := 0; j <= len(b); j++ {
		row = append(row, j)
	}
	for i := 1; i <= len(a); i++ {
		previous := row[0]
		row[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			next := previous + cost
			if row[j]+1 < next {
				next = row[j] + 1
			}
			if row[j-1]+1 < next {
				next = row[j-1] + 1
			}
			previous = row[j]
			row[j] = next
		}
	}
	return row[len(b)]
}
