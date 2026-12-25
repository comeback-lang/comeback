package syntax

import (
	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/source"
)

// startsShared reports whether a shared type starts at token i, where a type is expected:
// the word `shared` with a type behind it, as in `shared Config` and `shared (func())`.
// Everywhere else the word is a name, as in `var x shared` and in `shared[int]`, which is a
// type of that name with its type argument.
func (p *parser) startsShared(i int) bool {
	if p.kindAt(i) != Ident || !p.isWord(p.toks[i], "shared") || i+1 >= len(p.toks) || !p.startsType(p.toks[i+1]) {
		return false
	}
	if p.isWord(p.toks[i+1], "from") {
		// `func f(t T) shared from t`: the clause of a result whose type has that name.
		// `shared from` with no name behind it is a shared value of the type `from`.
		return p.kindAt(i+2) != Ident && p.kindAt(i+2) != LeftParen && p.kindAt(i+2) != And
	}
	if p.toks[i+1].Kind != LeftBracket || p.toks[i+1].Span.Start != p.toks[i].Span.End {
		return true
	}
	end := p.closing(i + 1)
	return end >= 0 && end+1 < len(p.toks) && p.startsType(p.toks[end+1]) && !p.isWord(p.toks[end+1], "from")
}

// startsSharedArg is startsShared where an expression is read, as between the brackets of
// `load[shared Config](path)`. There `shared(x)` is a call, `shared * x` a product and
// `shared[i]` an element, so only what no expression goes on with starts a type. The
// checker reads a call and a product as types where it expects one.
func (p *parser) startsSharedArg() bool {
	if !p.isWord(p.tok(), "shared") {
		return false
	}
	i := p.pos + 1
	if p.kindAt(i) == LeftBracket && p.kindAt(i+1) == RightBracket {
		return true
	}
	for p.kindAt(i) == LeftBracket {
		i = p.closing(i) + 1
		if i <= 0 {
			return false
		}
	}
	switch p.kindAt(i) {
	case Ident:
		return !p.isWord(p.toks[i], "or")
	case Map, Struct, Func, Interface:
		return true
	}
	return false
}

// sharedType reads a shared type from the word `shared` on.
//
// SharedType = "shared" CoreType .
func (p *parser) sharedType() (int32, bool) {
	word := p.tok()
	p.mark(ClassOwnership)
	p.advance()
	element, ok := p.coreType()
	if !ok {
		return 0, false
	}
	return p.add(Node{Kind: NodeSharedType, Span: p.span(word.Span.Start), A: element}), true
}

// sharedInExpression reads a shared type where an expression is read. What follows it is
// not the braces of a literal: a shared value is made with `shared(...)`.
func (p *parser) sharedInExpression() (int32, bool) {
	word := p.tok()
	node, ok := p.sharedType()
	if !ok {
		return 0, false
	}
	if p.tok().Kind != LeftBrace {
		return node, true
	}
	element := p.tree.Nodes[p.tree.Nodes[node].A]
	what := p.file.Slice(element.Span)
	d := diag.Diagnostic{
		Code:    diag.UnexpectedToken,
		Message: "a shared value is made with `shared(...)`",
		Primary: diag.Label{Span: p.tree.Nodes[node].Span, Text: "this is the type of a shared value"},
		Notes:   []string{"`shared(v)` moves a value into storage of its own, which every copy of the result owns together with the others"},
	}
	if end := p.closing(p.pos); end >= 0 && (element.Kind != NodeFuncType || p.tree.ListLen(p.tree.Nodes[element.B].A) == 0 || p.namedParams(p.tree.Nodes[element.B].A)) {
		close := p.toks[end].Span.End
		value := p.file.Slice(source.Span{Start: element.Span.Start, End: close})
		d.Fixes = []diag.Fix{{Span: source.Span{Start: word.Span.Start, End: close}, Replacement: "shared(" + value + ")", Text: "make the value, and share it"}}
	} else {
		d.Help = []string{"write the value between the parentheses, as in `shared(" + what + "{ ... })`"}
	}
	p.failParsed(d)
	return 0, false
}

// namedParams reports whether each parameter of a list has a name.
func (p *parser) namedParams(list int32) bool {
	for i := 0; i < p.tree.ListLen(list); i++ {
		if p.tree.ListLen(p.tree.Nodes[p.tree.ListAt(list, i)].A) == 0 {
			return false
		}
	}
	return true
}

// sharedOf returns the type `shared T` whose word stands at start, for a T that was read
// alone, as the type of a parameter that the word would name. The word binds like `*`: the
// marks behind T go around the shared type, as in `shared Config?`.
func (p *parser) sharedOf(start int, typ int32) int32 {
	n := p.tree.Nodes[typ]
	n.Span.Start = start
	switch n.Kind {
	case NodeOptionalType:
		n.A = p.sharedOf(start, n.A)
		return p.add(n)
	case NodeResultType:
		if n.A != 0 {
			n.A = p.sharedOf(start, n.A)
			return p.add(n)
		}
	}
	p.tree.Marks = append(p.tree.Marks, Mark{At: start, Class: ClassOwnership})
	return p.add(Node{Kind: NodeSharedType, Span: n.Span, A: typ})
}

// isShared reports whether the only names that a list of parameters or results gives are
// the word `shared`. `(shared Config)` is then a name and its type as in Go, or a type
// alone, and what stands around it decides.
func (p *parser) isShared(entries []paramEntry) bool {
	found := false
	for _, e := range entries {
		if e.name == 0 {
			continue
		}
		if e.flag != 0 || p.file.Slice(p.tree.Nodes[e.name].Span) != "shared" {
			return false
		}
		found = true
	}
	return found
}

// sharedTypes makes `shared Config` the type of its entry where the list cannot be read with
// `shared` as a name: another entry is a type alone, or the name would stand there twice. In a
// list of results it is the type wherever no other entry has a name, as in `(int, shared Config)`:
// `(v any, shared bool)` has two names, and `(ok, shared bool)` two types.
func (p *parser) sharedTypes(entries []paramEntry, results bool) {
	if !p.isShared(entries) {
		return
	}
	names, bare := 0, entries[len(entries)-1].name == 0
	for _, e := range entries {
		if e.name != 0 {
			names++
		} else if e.flag != 0 || p.tree.Nodes[e.typ].Kind != NodeIdent {
			bare = true
		}
	}
	if names == 1 && !bare && !results {
		return
	}
	for i, e := range entries {
		if e.name != 0 {
			entries[i] = paramEntry{typ: p.sharedOf(p.start(e.name), e.typ)}
		}
	}
}

// withoutBody reads the lists of a signature that no body follows again: in the type of a
// function, or a method that an interface lists, `(shared Config)` is a shared type and not a
// parameter with the name `shared`. A function that is declared keeps the name, as Go has it.
func (p *parser) withoutBody(signature int32) {
	n := p.tree.Nodes[signature]
	p.tree.Nodes[signature].A = p.typesAlone(n.A)
	p.tree.Nodes[signature].B = p.typesAlone(n.B)
}

// typesAlone returns a list of parameters or results in which `shared` is the only name with
// that name read as a part of the type, and every other list as it is.
func (p *parser) typesAlone(list int32) int32 {
	entries := []int32{}
	for i := 0; i < p.tree.ListLen(list); i++ {
		n := p.tree.Nodes[p.tree.ListAt(list, i)]
		names := p.tree.ListLen(n.A)
		if names == 0 {
			return list
		}
		last := p.tree.ListAt(n.A, names-1)
		if n.Flag != 0 || p.file.Slice(p.tree.Nodes[last].Span) != "shared" {
			return list
		}
		for j := 0; j+1 < names; j++ {
			entries = append(entries, p.tree.ListAt(n.A, j))
		}
		entries = append(entries, p.sharedOf(p.start(last), n.B))
	}
	if len(entries) == 0 {
		return list
	}
	params := []int32{}
	for _, typ := range entries {
		params = append(params, p.add(Node{Kind: NodeParam, Span: p.tree.Nodes[typ].Span, A: p.addList([]int32{}), B: typ}))
	}
	return p.addList(params)
}
