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

// Type       = [ PlainType ] "!" PlainType | PlainType .
// PlainType  = CoreType { "?" } .
//
// The postfix `?` applies to the whole type on its left: `[]int?` is an optional slice,
// and a slice of optional numbers is `[](int?)`. `!` binds loosest and does not chain.
// In a parameter list a name followed by `!` is a type, so `(x ! error)` has one
// parameter without a name, of type `x ! error`.
func (p *parser) parseType() (int32, bool) {
	start := p.tok().Span.Start
	value := int32(0)
	if p.tok().Kind != Not {
		v, ok := p.plainType()
		if !ok {
			return 0, false
		}
		if p.tok().Kind != Not {
			return v, true
		}
		value = v
	}
	failure, ok := p.errorType()
	if !ok {
		return 0, false
	}
	return p.add(Node{Kind: NodeResultType, Span: p.span(start), A: value, B: failure}), true
}

// errorType parses the `! E` of a result type, from the `!` on.
func (p *parser) errorType() (int32, bool) {
	bang := p.tok()
	p.mark(ClassResult)
	p.advance()
	if !p.startsType(p.tok()) {
		d := p.expected("a type", "the type of the error goes here")
		d.Related = []diag.Label{{Span: bang.Span, Text: "in a type, `!` is followed by the type of the error, as in `int ! error`"}}
		p.fail(d)
		return 0, false
	}
	failure, ok := p.plainType()
	if !ok {
		return 0, false
	}
	if p.tok().Kind == Not {
		p.fail(diag.Diagnostic{
			Code:    diag.UnexpectedToken,
			Message: "a result type has one `!`",
			Primary: diag.Label{Span: p.tok().Span, Text: "a second `!` cannot follow here"},
			Related: []diag.Label{{Span: bang.Span, Text: "the error type starts after this `!`"}},
			Help:    []string{"when the value or the error is itself a result, put it in parentheses, as in `(int ! ParseError) ! error`"},
		})
		return 0, false
	}
	return failure, true
}

// plainType parses a type without a `!` of its own.
func (p *parser) plainType() (int32, bool) {
	start := p.tok().Span.Start
	node, ok := p.coreType()
	if !ok {
		return 0, false
	}
	for p.tok().Kind == Question {
		p.mark(ClassOptional)
		p.advance()
		node = p.add(Node{Kind: NodeOptionalType, Span: p.span(start), A: node})
	}
	return node, true
}

// CoreType      = TypeName | TypeLit | "(" Type ")" .
// TypeName      = identifier .
// TypeLit       = ArrayType | SliceType | MapType | StructType | InterfaceType |
//
//	PointerType | SharedType | FunctionType | ChannelType .
//
// ArrayType     = "[" ( Expression | "..." ) "]" CoreType .
// SliceType     = "[" "]" CoreType .
// MapType       = "map" "[" PlainType "]" CoreType .
// PointerType   = "*" CoreType .
// FunctionType  = "func" Signature .
// ChannelType   = ( "chan" [ "<-" ] | "<-" "chan" ) CoreType .
//
// As in Go, a `<-` belongs to the leftmost `chan` it may: `chan<- chan int` sends channels.
//
// A function type reaches as far as its signature does: `func() int?` returns an
// optional number, and a function that may be missing is written `(func() int)?`.
func (p *parser) coreType() (int32, bool) {
	tok := p.tok()
	start := tok.Span.Start
	node := int32(0)
	// `mutating func(...)` and `once func(...)`: the types of a function that may change what
	// it captured, and of one that is called at most once.
	marked := uint32(0)
	if p.startsMarkedFunc() {
		flag, ok := p.markedFunc()
		if !ok {
			return 0, false
		}
		tok, marked = p.tok(), flag
	}
	switch tok.Kind {
	case Ident:
		if p.isWord(tok, "view") && p.peek().Kind == Struct {
			p.mark(ClassOwnership)
			p.fail(diag.Diagnostic{
				Code:    diag.UnexpectedToken,
				Message: "a `view struct` is declared with a name",
				Primary: diag.Label{Span: source.Span{Start: tok.Span.Start, End: p.peek().Span.End}, Text: "expected the name of a type here"},
				Notes:   []string{"a value of a `view struct` borrows, and a message about it names its type"},
				Help:    []string{"declare the type first, as in `type Row view struct { ... }`, and write its name here"},
			})
			return 0, false
		}
		if p.startsShared(p.pos) {
			return p.sharedType()
		}
		node = p.ident()
		if p.tok().Kind == Period && p.peek().Kind == Ident {
			// A type of another package: `shapes.Circle`.
			p.advance()
			name := p.ident()
			node = p.add(Node{Kind: NodeSelector, Span: p.span(start), A: node, B: name})
		}
		if p.tok().Kind == LeftBracket && p.tok().Span.Start == p.previousEnd(0) {
			args, ok := p.typeArgs()
			if !ok {
				return 0, false
			}
			node = p.add(Node{Kind: NodeInstance, Span: p.span(start), A: node, B: args})
		}
	case LeftBracket:
		open := tok
		p.advance()
		p.parens++
		kind := NodeArrayType
		flag := uint32(0)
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
		element, ok := p.coreType()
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
		key, ok := p.plainType()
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
		value, ok := p.coreType()
		if !ok {
			return 0, false
		}
		node = p.add(Node{Kind: NodeMapType, Span: p.span(start), A: key, B: value})
	case Struct:
		s, ok := p.structType(0)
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
		p.advance()
		if !p.startsType(p.tok()) {
			d := p.expected("a type", "the type of the value the pointer owns goes here")
			d.Related = []diag.Label{{Span: tok.Span, Text: "this `*` starts a pointer type, as in `*Node`"}}
			p.fail(d)
			return 0, false
		}
		element, ok := p.coreType()
		if !ok {
			return 0, false
		}
		node = p.add(Node{Kind: NodePointerType, Span: p.span(start), A: element})
	case Func:
		p.advance()
		if name := p.tok(); name.Kind == Ident && p.peek().Kind == LeftParen {
			p.fail(diag.Diagnostic{
				Code:    diag.UnexpectedToken,
				Message: "a function type has no name",
				Primary: diag.Label{Span: name.Span, Text: "expected `(` here"},
				Notes:   []string{"a function type says what a function takes and returns, as in `func(int) string`; any function of that shape has the type, whatever its name"},
				Fixes:   []diag.Fix{{Span: source.Span{Start: tok.Span.End, End: name.Span.End}, Replacement: "", Text: "remove the name"}},
			})
			return 0, false
		}
		if p.tok().Kind != LeftParen {
			d := p.expected("`(`", "a function type lists its parameters after `func`")
			d.Help = []string{"a function type is written as in `func(int) string`"}
			p.fail(d)
			return 0, false
		}
		signature, _, ok := p.signature()
		if !ok {
			return 0, false
		}
		p.withoutBody(signature)
		node = p.add(Node{Kind: NodeFuncType, Flag: marked, Span: p.span(start), B: signature})
	case Interface:
		i, ok := p.interfaceType()
		if !ok {
			return 0, false
		}
		node = i
	case Chan, Arrow:
		c, ok := p.chanType()
		if !ok {
			return 0, false
		}
		node = c
	default:
		p.fail(p.expected("a type", "this cannot start a type"))
		return 0, false
	}
	return node, true
}

// chanType parses a channel type, from its first token on: `chan` or `<-`.
func (p *parser) chanType() (int32, bool) {
	first := p.tok()
	start := first.Span.Start
	flag := uint32(0)
	p.advance()
	switch {
	case first.Kind == Arrow:
		if p.tok().Kind != Chan {
			d := p.expected("`chan`", "a type that starts with `<-` goes on with `chan`")
			d.Related = []diag.Label{{Span: first.Span, Text: "`<-chan T` is a channel to receive from"}}
			p.fail(d)
			return 0, false
		}
		flag = FlagReceives
		p.advance()
		if second := p.tok(); second.Kind == Arrow && second.Span.Start == p.previousEnd(0) {
			p.fail(diag.Diagnostic{
				Code:    diag.UnexpectedToken,
				Message: "a channel type has one `<-`",
				Primary: diag.Label{Span: second.Span, Text: "a second `<-` cannot follow here"},
				Related: []diag.Label{{Span: first.Span, Text: "this one says that the channel is only received from"}},
				Notes:   []string{"`<-chan T` is a channel to receive from, `chan<- T` one to send on, and `chan T` is for both"},
				Fixes:   []diag.Fix{{Span: source.Span{Start: start, End: second.Span.End}, Replacement: "chan", Text: "for a channel that is used both ways, write `chan` alone"}},
			})
			return 0, false
		}
	case p.tok().Kind == Arrow:
		flag = FlagSends
		p.advance()
	}
	if !p.startsType(p.tok()) {
		d := p.expected("a type", "the type of the values that go through the channel goes here")
		d.Related = []diag.Label{{Span: source.Span{Start: start, End: p.previousEnd(start)}, Text: "this starts a channel type, as in `" + p.file.Slice(source.Span{Start: start, End: p.previousEnd(start)}) + " int`"}}
		p.fail(d)
		return 0, false
	}
	element, ok := p.coreType()
	if !ok {
		return 0, false
	}
	return p.add(Node{Kind: NodeChanType, Flag: flag, Span: p.span(start), A: element}), true
}

// InterfaceType = "interface" "{" { InterfaceElem ";" } "}" .
// InterfaceElem = MethodSpec | TypeUnion .
// MethodSpec    = [ Mode ] identifier Signature .
// TypeUnion     = TypeTerm { "|" TypeTerm } .
// TypeTerm      = [ "~" ] PlainType .
//
// The semicolon before the closing brace may be left out. The mode before the name of a
// method is the mode of its receiver.
func (p *parser) interfaceType() (int32, bool) {
	keyword := p.tok()
	start := keyword.Span.Start
	p.advance()
	if p.tok().Kind != LeftBrace {
		d := p.expected("`{`", "the methods or the member types of an interface go between braces")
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
	elements := []int32{}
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
				Help:    []string{"add `}` after the last line of the interface type"},
			})
			return 0, false
		}
		if _, column := p.file.Position(tok.Span.Start); tok.Kind == Func && column == 1 {
			// A declaration that starts in the first column: the interface was left open.
			p.fail(diag.Diagnostic{
				Code:    diag.UnexpectedToken,
				Message: "expected `}`, found keyword `func`",
				Primary: diag.Label{Span: tok.Span, Text: "a function cannot be declared inside an interface type"},
				Related: []diag.Label{{Span: open.Span, Text: "this `{` has no matching `}`"}},
				Help:    []string{"add `}` after the last line of the interface type"},
			})
			return 0, false
		}
		element, ok := p.interfaceElement()
		if !ok {
			return 0, false
		}
		elements = append(elements, element)
		switch k := p.tok().Kind; {
		case k == Semicolon || k == RightBrace:
		case k == Comma:
			p.fail(diag.Diagnostic{
				Code:    diag.UnexpectedToken,
				Message: "the lines of an interface type are not separated by commas",
				Primary: diag.Label{Span: p.tok().Span, Text: "expected the end of the line, `;` or `|`"},
				Help:    []string{"the member types of a union are separated by `|`, as in `interface { Circle | Square }`; methods stand on lines of their own"},
			})
			return 0, false
		default:
			e := p.tree.Nodes[element]
			if e.Kind == NodeUnion && p.tree.ListLen(e.A) == 1 && p.tree.Nodes[p.tree.ListAt(e.A, 0)].Kind == NodeIdent && p.startsType(p.tok()) {
				name := p.file.Slice(e.Span)
				p.fail(diag.Diagnostic{
					Code:    diag.UnexpectedToken,
					Message: "an interface type has no fields",
					Primary: diag.Label{Span: source.Span{Start: e.Span.Start, End: p.tok().Span.End}, Text: "this reads as a field named `" + name + "`"},
					Help:    []string{"an interface lists methods, as in `" + name + "() " + p.file.Slice(p.tok().Span) + "`; fields belong to a struct"},
				})
				return 0, false
			}
			p.fail(p.expected("the end of the line", "each method or union stands on a line of its own, or after `;`"))
			return 0, false
		}
	}
	p.advance()
	p.braces--
	return p.add(Node{Kind: NodeInterfaceType, Span: p.span(start), A: p.addList(elements)}), true
}

func (p *parser) interfaceElement() (int32, bool) {
	tok := p.tok()
	start := tok.Span.Start
	flag := uint32(0)
	if p.isMode(tok) && (p.peek().Kind == Ident && p.peekAt(2).Kind == LeftParen || p.peek().Kind == Var && p.peekAt(2).Kind == Ident && p.peekAt(3).Kind == LeftParen) {
		flag = p.mode()
		if p.tok().Kind == Var {
			return 0, false // `sink var`, reported by mode
		}
	}
	if p.tok().Kind == Ident && p.peek().Kind == LeftBracket && p.afterBrackets(1).Kind == LeftParen {
		// `Map[U any](f func(T) U) []U`: Go has no such method in an interface, and
		// comeback has none either (decision 1 of the plan of milestone 8).
		name := p.file.Slice(p.tok().Span)
		p.advance()
		p.fail(diag.Diagnostic{
			Code:    diag.UnexpectedToken,
			Message: "the method `" + name + "` of an interface has type parameters",
			Primary: diag.Label{Span: p.group(), Text: "a method that an interface asks for takes no type parameters"},
			Notes:   []string{"an interface value finds its methods in a table with one entry for each method, and a method with type parameters would need an entry for every list of type arguments, which is not known when the table is made"},
			Help:    []string{"give the type parameters to the interface, as in `type Mapper[U any] interface { " + name + "(...) }`, or write a function that takes the interface value"},
		})
		return 0, false
	}
	if p.tok().Kind == Ident && p.peek().Kind == LeftParen {
		name := p.ident()
		signature, single, ok := p.signatureOf(true)
		if !ok || single && !p.clauseOfDeclaration(signature, name, "method") {
			return 0, false
		}
		p.withoutBody(signature)
		return p.add(Node{Kind: NodeMethodSpec, Flag: flag, Span: p.span(start), A: name, B: signature}), true
	}
	terms := []int32{}
	for {
		if p.tok().Kind == Func && len(terms) == 0 && p.peek().Kind != LeftParen {
			// `func Area() float64`. A `func` that a parenthesis follows is a function
			// type, a member of a union as any other type.
			p.fail(diag.Diagnostic{
				Code:    diag.UnexpectedToken,
				Message: "a method of an interface is written without `func`",
				Primary: diag.Label{Span: p.tok().Span, Text: "expected the name of the method here"},
				Fixes:   []diag.Fix{{Span: source.Span{Start: p.tok().Span.Start, End: p.peek().Span.Start}, Replacement: "", Text: "remove `func`"}},
			})
			return 0, false
		}
		if !p.startsType(p.tok()) && p.tok().Kind != Tilde {
			what := "a method or a type"
			label := "an interface lists methods, as in `Area() float64`, or member types, as in `Circle | Square`"
			if len(terms) > 0 {
				what = "a type after `|`"
				label = "the next member type of the union goes here"
			}
			p.fail(p.expected(what, label))
			return 0, false
		}
		term, _, ok := p.typeTerm(len(terms) > 0)
		if !ok {
			return 0, false
		}
		terms = append(terms, term)
		if p.tok().Kind != Or {
			break
		}
		p.advance()
	}
	return p.add(Node{Kind: NodeUnion, Span: p.span(start), A: p.addList(terms)}), true
}

// StructType    = "struct" "{" { FieldDecl ";" } "}" .
// FieldDecl     = IdentifierList Type | EmbeddedField .
// EmbeddedField = TypeName [ TypeArgs ] .
//
// The semicolon before the closing brace may be left out.
//
// flag is FlagView for a `view struct`. The parser stands at `struct`.
func (p *parser) structType(flag uint32) (int32, bool) {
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
		field, ok := p.field(flag == FlagView)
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
	return p.add(Node{Kind: NodeStructType, Flag: flag, Span: p.span(start), A: p.addList(fields)}), true
}

// embedsInstance reports whether a field that starts at the current name is an embedded
// type with type arguments, as in `List[int]`, and not a field of an array type, as in
// `list [4]int`: after the brackets of an instance the field ends. A `?` that stands there
// makes an optional of it, which field refuses.
func (p *parser) embedsInstance() bool {
	open := p.peek()
	if open.Kind != LeftBracket || open.Span.Start != p.tok().Span.End || p.peekAt(2).Kind == RightBracket {
		return false
	}
	k := p.afterBrackets(1).Kind
	return k == Semicolon || k == RightBrace || k == String || k == Question
}

// embeddedOptional reports a field that is an optional without a name, as in `arena.Ref[Node]?`.
func (p *parser) embeddedOptional(typ int32) {
	held := p.tree.Nodes[typ].A
	if p.tree.Nodes[held].Kind == NodeInstance {
		held = p.tree.Nodes[held].A
	}
	if p.tree.Nodes[held].Kind == NodeSelector {
		held = p.tree.Nodes[held].B
	}
	at := p.tree.Nodes[typ].Span
	d := diag.Diagnostic{
		Code:    diag.UnexpectedToken,
		Message: "a struct cannot embed `" + p.file.Slice(at) + "`, which is an optional",
		Primary: diag.Label{Span: at, Text: "this value may be absent, and has no name"},
		Notes:   []string{"an embedded field is the name of a type alone, whose fields and methods the struct has too: an optional has none until it is unwrapped"},
	}
	if p.tree.Nodes[held].Kind == NodeIdent {
		name := lowerFirst(p.file.Slice(p.tree.Nodes[held].Span))
		d.Fixes = []diag.Fix{{Span: source.Span{Start: at.Start, End: at.Start}, Replacement: name + " ", Text: "give the field a name"}}
	}
	p.fail(d)
}

// field parses one line of a struct type. In a `view struct` a field may be marked `sink`:
// the view owns it.
func (p *parser) field(view bool) (int32, bool) {
	tok := p.tok()
	start := tok.Span.Start
	switch {
	case tok.Kind == Mul:
		d := diag.Diagnostic{
			Code:    diag.UnexpectedToken,
			Message: "a struct cannot embed a pointer",
			Primary: diag.Label{Span: tok.Span, Text: "expected the name of a field here"},
			Notes:   []string{"an embedded field is the name of a type alone; a pointer is held in a field that has a name"},
		}
		if p.peek().Kind == Ident {
			typeName := p.file.Slice(p.peek().Span)
			written := typeName
			if p.peekAt(2).Kind == Period && p.peekAt(3).Kind == Ident {
				// A type of another package: the field is named after the type.
				typeName = p.file.Slice(p.peekAt(3).Span)
				written += "." + typeName
			}
			d.Help = []string{"give the field a name, as in `" + lowerFirst(typeName) + " *" + written + "`"}
		}
		p.fail(d)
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
	if k := p.peek().Kind; k == Semicolon || k == RightBrace || k == String || k == Period || k == Question || p.embedsInstance() {
		typ, ok := p.parseType()
		if !ok {
			return 0, false
		}
		if p.tree.Nodes[typ].Kind == NodeOptionalType {
			p.embeddedOptional(typ)
			return 0, false
		}
		node = p.add(Node{Kind: NodeField, Flag: FlagEmbedded, Span: p.span(start), A: p.addList([]int32{}), B: typ})
	} else {
		names, ok := p.identifierList("field")
		if !ok {
			return 0, false
		}
		flag := uint32(0)
		if p.modeOfField() {
			word := p.tok()
			flag = p.mode()
			if flag != FlagSink || !view {
				p.fieldMode(names, word, flag, view)
				return 0, false
			}
		}
		if !p.startsType(p.tok()) {
			p.fail(p.expected("a type", "the type of the field goes here"))
			return 0, false
		}
		typ, ok := p.parseType()
		if !ok {
			return 0, false
		}
		node = p.add(Node{Kind: NodeField, Flag: flag, Span: p.span(start), A: p.addList(names), B: typ})
	}
	if p.tok().Kind == String {
		p.unsupportedWithHelp(p.tok().Span, "struct tags", []string{"remove the tag: nothing can read it yet"})
		return 0, false
	}
	return node, true
}

// modeOfField reports whether the current token is a mode that stands between the name of a
// field and its type. Alone, `sink` and `inout` are the names of types, as in Go code.
func (p *parser) modeOfField() bool {
	if !p.isMode(p.tok()) {
		return false
	}
	next := p.peek()
	if next.Kind == LeftBracket && next.Span.Start == p.tok().Span.End {
		return false // `sink[int]`: a type with its type arguments
	}
	return next.Kind == Var || p.startsType(next)
}

// fieldMode reports a mode on a field that takes none: every mode in an ordinary struct,
// and `inout` in a `view struct`. word is the mode, and the parser stands behind it.
func (p *parser) fieldMode(names []int32, word Token, flag uint32, view bool) {
	field := "`" + p.tree.Name(names[0]) + "`"
	mode := source.Span{Start: word.Span.Start, End: p.previousEnd(word.Span.Start)}
	fix := diag.Fix{Span: source.Span{Start: word.Span.Start, End: p.tok().Span.Start}, Replacement: ""}
	d := diag.Diagnostic{
		Code:    diag.UnexpectedToken,
		Message: "the field " + field + " is marked `" + p.file.Slice(mode) + "`, and a field of a struct has no mode",
		Primary: diag.Label{Span: mode, Text: "a mode says what a function may do with a parameter"},
		Notes:   []string{"a struct owns what its fields hold, so a field is written with its name and its type alone; only a `view struct`, whose fields borrow, marks one with `sink`"},
	}
	if view {
		d.Message = "the field " + field + " of a `view struct` is marked `" + p.file.Slice(mode) + "`, and a view only reads what it borrows"
		d.Primary.Text = "a field of a view takes no mode but `sink`"
		d.Notes = []string{"a field of a `view struct` reads as a parameter does: a value of a copy type is copied, anything else is borrowed for reading, and a field that is marked `sink` belongs to the view", "to write to a value that something else owns, take it as an `inout` parameter of the function that writes"}
		fix.Text = "to borrow the value for reading, write no mode"
	} else {
		fix.Text = "write the field without a mode"
	}
	d.Fixes = []diag.Fix{fix}
	p.fail(d)
}

// constraintInReceiver reports a receiver that repeats the constraints of its type, as
// `func (p Pair[K comparable, V any]) Len() int`: the token is the first constraint.
// Each constraint in the list is marked for removal.
func (p *parser) constraintInReceiver(open Token) {
	d := diag.Diagnostic{
		Code:    diag.UnexpectedToken,
		Message: "the receiver of a method names the type parameters of its type, and not their constraints",
		Primary: diag.Label{Span: p.tok().Span, Text: "a constraint is written where the type is declared"},
		Related: []diag.Label{{Span: open.Span, Text: "the names of the type parameters start here"}},
		Notes:   []string{"the constraints of a type are said once, in its declaration; a method takes them from there, and gives the type parameters names of its own choice"},
	}
	// From the end of each name to the comma or the bracket that follows its
	// constraint, as far as the list goes on this line.
	src := p.file.Text
	from, depth := p.previousEnd(0), 0
	starts, ends := []int{}, []int{}
	for at := from; at < len(src) && src[at] != '\n'; at++ {
		switch ch := src[at]; {
		case ch == '[' || ch == '(' || ch == '{':
			depth++
		case (ch == ',' || ch == ']') && depth == 0:
			if from >= 0 && from < at {
				starts = append(starts, from)
				ends = append(ends, at)
			}
			from = -1
			if ch == ']' {
				at = len(src)
				break
			}
			// The next name: its constraint starts at the first space after it.
			next := at + 1
			for next < len(src) && src[next] == ' ' {
				next++
			}
			for next < len(src) && src[next] != ' ' && src[next] != ',' && src[next] != ']' && src[next] != '\n' {
				next++
			}
			if next < len(src) && src[next] == ' ' {
				from = next
			}
		case ch == ']' || ch == ')' || ch == '}':
			depth--
		}
	}
	if len(starts) > 0 {
		// One fix takes every constraint out: a fix that left one of them in place
		// would leave the mistake in place.
		kept, pos := "", starts[0]
		for i, start := range starts {
			kept += src[pos:start]
			pos = ends[i]
		}
		d.Fixes = []diag.Fix{{Span: source.Span{Start: starts[0], End: ends[len(ends)-1]}, Replacement: kept, Text: "name the type parameters alone"}}
	}
	p.fail(d)
}

// TypeArgs = "[" Type { "," Type } [ "," ] "]" .
//
// The arguments of a type that takes types, as in `unsafe.Ptr[int]`. The opening
// bracket stands right after the name of the type. An argument may be a result type,
// with its value as in `Cell[int ! error]` or without one as in `Cell[! error]`.
func (p *parser) typeArgs() (int32, bool) {
	open := p.tok()
	p.advance()
	p.parens++
	args := []int32{}
	for {
		// `! E` is a type argument as well: the result type without a value.
		if !p.startsType(p.tok()) && p.tok().Kind != Not {
			d := p.expected("a type", "a type argument goes here")
			d.Related = []diag.Label{{Span: open.Span, Text: "the type argument list starts here"}}
			p.fail(d)
			return 0, false
		}
		arg, ok := p.parseType()
		if !ok {
			return 0, false
		}
		args = append(args, arg)
		if p.inRecv && p.parens == 2 && p.tree.Nodes[arg].Kind == NodeIdent && p.startsType(p.tok()) {
			p.constraintInReceiver(open)
			return 0, false
		}
		if !p.separator(open, "type argument list", "type argument", RightBracket) {
			return 0, false
		}
		if p.tok().Kind == RightBracket {
			break
		}
	}
	p.advance()
	p.parens--
	return p.addList(args), true
}
