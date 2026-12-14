// Package syntax turns source text into tokens and tokens into a syntax tree.
package syntax

import "github.com/comeback-lang/comeback/internal/source"

// Kind identifies a token.
type Kind uint8

// The token kinds. The order within each group does not matter, but the groups are used:
// keywords lie between keywordFirst and keywordLast.
const (
	EOF Kind = iota

	Ident
	Int
	Float
	Imaginary
	Rune
	String

	keywordFirst
	Break
	Case
	Chan
	Const
	Continue
	Default
	Defer
	Else
	Fallthrough
	For
	Func
	Go
	Goto
	If
	Import
	Interface
	Map
	Package
	Range
	Return
	Select
	Struct
	Switch
	Type
	Var
	keywordLast

	Add          // +
	Sub          // -
	Mul          // *
	Quo          // /
	Rem          // %
	And          // &
	Or           // |
	Xor          // ^
	Shl          // <<
	Shr          // >>
	AndNot       // &^
	AddAssign    // +=
	SubAssign    // -=
	MulAssign    // *=
	QuoAssign    // /=
	RemAssign    // %=
	AndAssign    // &=
	OrAssign     // |=
	XorAssign    // ^=
	ShlAssign    // <<=
	ShrAssign    // >>=
	AndNotAssign // &^=
	LogicalAnd   // &&
	LogicalOr    // ||
	Arrow        // <-
	Inc          // ++
	Dec          // --
	Equal        // ==
	Less         // <
	Greater      // >
	Assign       // =
	Not          // !
	Tilde        // ~
	NotEqual     // !=
	LessEqual    // <=
	GreaterEqual // >=
	Define       // :=
	Ellipsis     // ...
	LeftParen    // (
	LeftBracket  // [
	LeftBrace    // {
	Comma        // ,
	Period       // .
	RightParen   // )
	RightBracket // ]
	RightBrace   // }
	Semicolon    // ; written out, or inserted at the end of a line
	Colon        // :
	Question     // ? comeback's optional type marker
	kindCount
)

// Token is one token of a source file.
type Token struct {
	Kind Kind
	Span source.Span
	// Bad is set on a token the lexer already reported as malformed, and on the end of file
	// when the lexer could not tell where the program ends. The parser reports nothing
	// about a construct that holds such a token: that mistake has had its message.
	Bad bool
}

var kindText = [kindCount]string{
	EOF: "end of file", Ident: "identifier", Int: "integer literal", Float: "floating point literal",
	Imaginary: "imaginary literal", Rune: "character literal", String: "string literal",
	Break: "break", Case: "case", Chan: "chan", Const: "const", Continue: "continue",
	Default: "default", Defer: "defer", Else: "else", Fallthrough: "fallthrough", For: "for",
	Func: "func", Go: "go", Goto: "goto", If: "if", Import: "import", Interface: "interface",
	Map: "map", Package: "package", Range: "range", Return: "return", Select: "select",
	Struct: "struct", Switch: "switch", Type: "type", Var: "var",
	Add: "+", Sub: "-", Mul: "*", Quo: "/", Rem: "%", And: "&", Or: "|", Xor: "^", Shl: "<<",
	Shr: ">>", AndNot: "&^", AddAssign: "+=", SubAssign: "-=", MulAssign: "*=", QuoAssign: "/=",
	RemAssign: "%=", AndAssign: "&=", OrAssign: "|=", XorAssign: "^=", ShlAssign: "<<=",
	ShrAssign: ">>=", AndNotAssign: "&^=", LogicalAnd: "&&", LogicalOr: "||", Arrow: "<-",
	Inc: "++", Dec: "--", Equal: "==", Less: "<", Greater: ">", Assign: "=", Not: "!",
	Tilde: "~", NotEqual: "!=", LessEqual: "<=", GreaterEqual: ">=", Define: ":=",
	Ellipsis: "...", LeftParen: "(", LeftBracket: "[", LeftBrace: "{", Comma: ",", Period: ".",
	RightParen: ")", RightBracket: "]", RightBrace: "}", Semicolon: ";", Colon: ":",
	Question: "?",
}

// String returns the spelling of a keyword or operator, or a description of the other kinds.
func (k Kind) String() string {
	if k < kindCount {
		return kindText[k]
	}
	return "token"
}

// IsKeyword reports whether a kind is one of the reserved words.
func (k Kind) IsKeyword() bool {
	return k > keywordFirst && k < keywordLast
}

// keywords maps the spelling of each reserved word to its kind. These are Go's 25. The
// words comeback adds (inout, sink, view, from, shared, or, extern, blocking, enum) are
// contextual and reach the parser as identifiers.
var keywords = map[string]Kind{
	"break": Break, "case": Case, "chan": Chan, "const": Const, "continue": Continue,
	"default": Default, "defer": Defer, "else": Else, "fallthrough": Fallthrough, "for": For,
	"func": Func, "go": Go, "goto": Goto, "if": If, "import": Import, "interface": Interface,
	"map": Map, "package": Package, "range": Range, "return": Return, "select": Select,
	"struct": Struct, "switch": Switch, "type": Type, "var": Var,
}

type operator struct {
	text string
	kind Kind
}

// operators lists every operator and delimiter, longest first, so that the first one that
// matches the input is the longest one that does.
var operators = []operator{
	{"<<=", ShlAssign}, {">>=", ShrAssign}, {"&^=", AndNotAssign}, {"...", Ellipsis},
	{"<<", Shl}, {">>", Shr}, {"&^", AndNot}, {"+=", AddAssign}, {"-=", SubAssign},
	{"*=", MulAssign}, {"/=", QuoAssign}, {"%=", RemAssign}, {"&=", AndAssign},
	{"|=", OrAssign}, {"^=", XorAssign}, {"&&", LogicalAnd}, {"||", LogicalOr},
	{"<-", Arrow}, {"++", Inc}, {"--", Dec}, {"==", Equal}, {"!=", NotEqual},
	{"<=", LessEqual}, {">=", GreaterEqual}, {":=", Define},
	{"+", Add}, {"-", Sub}, {"*", Mul}, {"/", Quo}, {"%", Rem}, {"&", And}, {"|", Or},
	{"^", Xor}, {"<", Less}, {">", Greater}, {"=", Assign}, {"!", Not}, {"~", Tilde},
	{"(", LeftParen}, {"[", LeftBracket}, {"{", LeftBrace}, {",", Comma}, {".", Period},
	{")", RightParen}, {"]", RightBracket}, {"}", RightBrace}, {";", Semicolon},
	{":", Colon}, {"?", Question},
}

// endsStatement reports whether a line break right after a token of this kind ends a
// statement, in which case the lexer inserts a semicolon. The rule is Go's, with one
// addition: `?`, because a type can end in it.
func endsStatement(k Kind) bool {
	switch k {
	case Ident, Int, Float, Imaginary, Rune, String, Break, Continue, Fallthrough, Return,
		Inc, Dec, RightParen, RightBracket, RightBrace, Question:
		return true
	}
	return false
}

// IsKeyword reports whether a word is a keyword of the language.
func IsKeyword(word string) bool {
	_, ok := keywords[word]
	return ok
}
