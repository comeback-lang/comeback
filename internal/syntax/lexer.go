package syntax

import (
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/nfc"
	"github.com/comeback-lang/comeback/internal/source"
)

type lexer struct {
	src    string
	pos    int
	toks   []Token
	diags  []diag.Diagnostic
	eofBad bool // the lexer lost track of where the program ends
	// nextBad marks the next token as one the parser must not complain about: a character
	// that starts no token was just reported, and what follows it is part of that mistake.
	nextBad bool
}

// Lex splits a file into tokens. The result always ends with an EOF token. Semicolons are
// inserted at line ends by Go's rule; an inserted semicolon has an empty span that sits
// right after the token it follows.
//
// A build of several files is lexed file by file, so that no token and no comment
// reaches from one file into the next: the tokens of each file end with an EOF token
// of their own, and every span is an offset of the build.
func Lex(file source.File) ([]Token, []diag.Diagnostic) {
	toks := []Token{}
	diags := []diag.Diagnostic{}
	for _, part := range file.Parts() {
		l := lexer{src: part.Text}
		l.lex()
		for _, tok := range l.toks {
			tok.Span = shifted(tok.Span, part.Start)
			toks = append(toks, tok)
		}
		for _, d := range l.diags {
			d.Primary.Span = shifted(d.Primary.Span, part.Start)
			related := []diag.Label{}
			for _, label := range d.Related {
				label.Span = shifted(label.Span, part.Start)
				related = append(related, label)
			}
			d.Related = related
			fixes := []diag.Fix{}
			for _, fix := range d.Fixes {
				fix.Span = shifted(fix.Span, part.Start)
				fixes = append(fixes, fix)
			}
			d.Fixes = fixes
			diags = append(diags, d)
		}
	}
	return toks, diags
}

func shifted(span source.Span, by int) source.Span {
	return source.Span{Start: span.Start + by, End: span.End + by}
}

// lex splits the text of one file into tokens.
func (l *lexer) lex() {
	if strings.HasPrefix(l.src, "\uFEFF") {
		l.pos = len("\uFEFF")
	}
	for {
		l.skipSpace()
		if l.pos >= len(l.src) {
			l.endLine()
			l.emit(EOF, l.pos, l.pos, l.eofBad)
			return
		}
		l.token()
	}
}

func (l *lexer) emit(kind Kind, start int, end int, bad bool) {
	l.toks = append(l.toks, Token{Kind: kind, Span: source.Span{Start: start, End: end}, Bad: bad || l.nextBad})
	l.nextBad = false
}

func (l *lexer) report(d diag.Diagnostic) {
	l.diags = append(l.diags, d)
}

// endLine inserts a semicolon if the last token can end a statement.
func (l *lexer) endLine() {
	if len(l.toks) == 0 {
		return
	}
	last := l.toks[len(l.toks)-1]
	if endsStatement(last.Kind) {
		l.emit(Semicolon, last.Span.End, last.Span.End, last.Bad)
	}
}

// byteAt returns the byte at an offset, or 0 past the end of the file.
func (l *lexer) byteAt(offset int) byte {
	if offset < len(l.src) {
		return l.src[offset]
	}
	return 0
}

// skipSpace moves past white space and comments.
func (l *lexer) skipSpace() {
	for l.pos < len(l.src) {
		c := l.src[l.pos]
		switch {
		case c == ' ' || c == '\t' || c == '\r':
			l.pos++
		case c == '\n':
			l.endLine()
			l.pos++
		case c == '/' && l.byteAt(l.pos+1) == '/':
			for l.pos < len(l.src) && l.src[l.pos] != '\n' {
				l.pos++
			}
		case c == '/' && l.byteAt(l.pos+1) == '*':
			length := strings.Index(l.src[l.pos+2:], "*/")
			if length < 0 {
				l.report(diag.Diagnostic{
					Code:    diag.UnterminatedComment,
					Message: "comment is not closed",
					Primary: diag.Label{
						Span: source.Span{Start: l.pos, End: l.pos + 2},
						Text: "the comment starts here and runs to the end of the file",
					},
					Help: []string{"close the comment with `*/`, or start each of its lines with `//`"},
				})
				l.eofBad = true
				l.pos = len(l.src)
				return
			}
			comment := l.src[l.pos : l.pos+2+length+2]
			if strings.Contains(comment, "\n") {
				l.endLine() // a comment that spans lines ends the line it starts on
			}
			l.pos += len(comment)
		default:
			return
		}
	}
}

func isLetter(r rune) bool {
	return r == '_' || unicode.IsLetter(r)
}

func isDecimal(c byte) bool {
	return c >= '0' && c <= '9'
}

// token scans the one token that starts at the current position.
func (l *lexer) token() {
	start := l.pos
	c := l.src[start]
	switch {
	case isDecimal(c) || c == '.' && isDecimal(l.byteAt(start+1)):
		l.number()
		return
	case c == '"':
		l.stringLit()
		return
	case c == '`':
		l.rawString()
		return
	case c == '\'':
		l.runeLit()
		return
	}

	r, width := utf8.DecodeRuneInString(l.src[start:])
	if isLetter(r) {
		l.pos += width
		marked := false
		for l.pos < len(l.src) {
			next, w := utf8.DecodeRuneInString(l.src[l.pos:])
			if unicode.IsMark(next) {
				// A name holds no mark, and one that has a mark is reported whole.
				marked = true
			} else if !isLetter(next) && !unicode.IsDigit(next) {
				break
			}
			l.pos += w
		}
		if marked {
			l.markedName(start)
		}
		kind, isKeyword := keywords[l.src[start:l.pos]]
		if !isKeyword {
			kind = Ident
		}
		l.emit(kind, start, l.pos, marked)
		return
	}
	for _, op := range operators {
		if strings.HasPrefix(l.src[start:], op.text) {
			l.pos += len(op.text)
			l.emit(op.kind, start, l.pos, false)
			return
		}
	}
	l.unexpected(r, width)
}

// markedName reports a name that holds a combining mark, as a file saved in the
// decomposed form of Unicode writes `ü`: `u` followed by U+0308. A name holds letters
// and digits, as in Go (ruling of 2026-12-13). The message names the letter and its
// code points and, where each letter of the name has a code point of its own in form C,
// offers the name written in that form.
func (l *lexer) markedName(start int) {
	name := l.src[start:l.pos]
	composed := nfc.String(name)
	valid := true
	for i, r := range composed {
		valid = valid && (isLetter(r) || (i > 0 && unicode.IsDigit(r)))
	}
	// The letter to show: the first one written with a mark or, when the name has no
	// form C, the first one that keeps its mark in that form.
	at, end, base := start, start, start
	for i := start; i < l.pos; {
		r, w := utf8.DecodeRuneInString(l.src[i:])
		if !unicode.IsMark(r) {
			base = i
			i += w
			continue
		}
		stop := i
		for stop < l.pos {
			next, nw := utf8.DecodeRuneInString(l.src[stop:])
			if !unicode.IsMark(next) {
				break
			}
			stop += nw
		}
		if end == start || (!valid && !l.composes(base, stop)) {
			at, end = base, stop
		}
		if valid || !l.composes(base, stop) {
			break
		}
		i = stop
	}
	letter := l.src[at:end]
	marks := "a combining mark"
	if utf8.RuneCountInString(letter) > 2 {
		marks = "combining marks"
	}
	first, _ := utf8.DecodeRuneInString(letter)
	d := diag.Diagnostic{
		Code:    diag.MarkInName,
		Message: "the name `" + name + "` writes `" + nfc.String(letter) + "` as `" + string(first) + "` followed by " + marks,
		Primary: diag.Label{Span: source.Span{Start: at, End: end}, Text: "`" + nfc.String(letter) + "` is " + nfc.Points(letter) + " here"},
		Notes: []string{
			"a name holds letters and digits only, as in Go, and a combining mark is neither: the file writes the letter in the decomposed form of Unicode, as some editors and systems save text",
		},
	}
	if valid {
		d.Notes = append(d.Notes, "`"+nfc.String(letter)+"` has a code point of its own in Unicode normalization form C: "+nfc.Points(nfc.String(letter)))
		d.Fixes = []diag.Fix{{Span: source.Span{Start: start, End: l.pos}, Replacement: composed, Text: "write the name in form C, with `" + nfc.String(letter) + "` as " + nfc.Points(nfc.String(letter))}}
		if others := l.markedAfter(end); others != "" {
			d.Notes = append(d.Notes, "the name writes "+others+" with a mark too")
			d.Fixes[0].Text = "write the name in form C, with one code point for each letter"
		}
	} else {
		d.Message = "the name `" + name + "` holds a combining mark"
		d.Primary.Text = "`" + nfc.String(letter) + "` is " + nfc.Points(letter) + " here, and has no code point of its own"
		d.Help = []string{"write the name with letters that Unicode writes with one code point each"}
	}
	l.report(d)
}

// markedAfter lists the letters of the name, after a place, that are written with
// marks, in form C: "`é`", "`é` and `ö`", or nothing.
func (l *lexer) markedAfter(from int) string {
	letters := []string{}
	base := from
	for i := from; i < l.pos; {
		r, w := utf8.DecodeRuneInString(l.src[i:])
		if !unicode.IsMark(r) {
			base = i
			i += w
			continue
		}
		stop := i
		for stop < l.pos {
			next, nw := utf8.DecodeRuneInString(l.src[stop:])
			if !unicode.IsMark(next) {
				break
			}
			stop += nw
		}
		letters = append(letters, "`"+nfc.String(l.src[base:stop])+"`")
		i = stop
	}
	switch len(letters) {
	case 0:
		return ""
	case 1:
		return letters[0]
	}
	return strings.Join(letters[:len(letters)-1], ", ") + " and " + letters[len(letters)-1]
}

// composes reports whether a letter written with marks, from start to end, is one code
// point in form C.
func (l *lexer) composes(start int, end int) bool {
	return utf8.RuneCountInString(nfc.String(l.src[start:end])) == 1
}

// unexpected reports a character that starts no token and moves past it.
func (l *lexer) unexpected(r rune, width int) {
	start := l.pos
	if r == utf8.RuneError && width <= 1 {
		// One message for a whole run of bytes that are not UTF-8.
		l.pos++
		for l.pos < len(l.src) {
			next, w := utf8.DecodeRuneInString(l.src[l.pos:])
			if next != utf8.RuneError || w != 1 {
				break
			}
			l.pos++
		}
		l.report(diag.Diagnostic{
			Code:    diag.UnexpectedCharacter,
			Message: "source is not valid UTF-8",
			Primary: diag.Label{Span: source.Span{Start: start, End: l.pos}, Text: "these bytes are not a UTF-8 character"},
			Help:    []string{"save the file with UTF-8 encoding"},
		})
		return
	}
	l.pos += width
	l.nextBad = true
	d := diag.Diagnostic{
		Code:    diag.UnexpectedCharacter,
		Message: "unexpected character " + describeRune(r),
		Primary: diag.Label{Span: source.Span{Start: start, End: l.pos}, Text: "no part of the language starts with this character"},
	}
	switch r {
	case '#':
		// Most likely a comment in the style of another language: the rest of the line
		// is its text, not code.
		d.Help = []string{"a comment starts with `//`"}
		for l.pos < len(l.src) && l.src[l.pos] != '\n' {
			l.pos++
		}
	case '\u201C', '\u201D':
		if l.typographicString(start) {
			return
		}
		d.Help = []string{"a string literal uses the plain double quote `\"`, not a typographic one"}
	case '\u2018', '\u2019':
		d.Help = []string{"a character literal uses the plain single quote `'`, not a typographic one"}
	case '\\':
		d.Help = []string{"a backslash has a meaning only inside string and character literals"}
	case '$', '@':
		d.Help = []string{"names consist of letters, digits and `_`"}
	}
	if unicode.IsMark(r) {
		// A mark joins the character before it on the screen: shown alone between
		// backquotes it would join a backquote.
		d.Message = "unexpected combining mark " + nfc.Points(string(r))
		d.Primary.Text = "a combining mark joins the character before it, and only a string, a character literal or a comment may hold one here"
	}
	l.report(d)
}

// typographicString handles text between typographic double quotes, which word processors
// put in place of plain ones. When the quote at start has a partner on the same line, the
// whole stretch is reported once and becomes a string token, so that the parser sees the
// program the way it was meant. It returns false when there is no partner.
func (l *lexer) typographicString(start int) bool {
	end := -1
	for i := l.pos; i < len(l.src) && l.src[i] != '\n'; {
		r, width := utf8.DecodeRuneInString(l.src[i:])
		if r == '\u201C' || r == '\u201D' {
			end = i + width
			break
		}
		i += width
	}
	if end < 0 {
		return false
	}
	inner := l.src[l.pos : end-len("\u201D")]
	l.pos = end
	l.nextBad = false
	d := diag.Diagnostic{
		Code:    diag.UnexpectedCharacter,
		Message: "string literal between typographic quotes",
		Primary: diag.Label{Span: source.Span{Start: start, End: end}, Text: "these quotes are not the plain double quote `\"`"},
		Notes:   []string{"word processors replace plain quotes with typographic ones; the language uses only the plain ones"},
	}
	if strings.ContainsAny(inner, "\"\\") {
		d.Help = []string{"replace both quotes with the plain double quote `\"`"}
	} else {
		d.Fixes = []diag.Fix{{Span: source.Span{Start: start, End: end}, Replacement: "\"" + inner + "\"", Text: "use plain double quotes"}}
	}
	l.report(d)
	l.emit(String, start, end, true)
	return true
}

// describeRune shows a character between backquotes if it can be printed, and by its code
// point otherwise.
func describeRune(r rune) string {
	if unicode.IsPrint(r) && r != '`' {
		return "`" + string(r) + "`"
	}
	hex := strings.ToUpper(strconv.FormatInt(int64(r), 16))
	return "U+" + strings.Repeat("0", max(4-len(hex), 0)) + hex
}

// ---- string and character literals

func (l *lexer) stringLit() {
	start := l.pos
	l.pos++
	bad := false
	for {
		c := l.byteAt(l.pos)
		if l.pos >= len(l.src) || c == '\n' {
			l.report(diag.Diagnostic{
				Code:    diag.UnterminatedString,
				Message: "string literal is not closed",
				Primary: diag.Label{
					Span: source.Span{Start: start, End: start + 1},
					Text: "the string starts here and is still open at the end of the line",
				},
				Help: []string{
					"add the closing `\"`",
					"for text that spans several lines, use a raw string between backquotes",
				},
			})
			bad = true
			break
		}
		if c == '"' {
			l.pos++
			break
		}
		if c == '\\' {
			if !l.escape('"') {
				bad = true
			}
			continue
		}
		_, width := utf8.DecodeRuneInString(l.src[l.pos:])
		l.pos += width
	}
	l.emit(String, start, l.pos, bad)
}

func (l *lexer) rawString() {
	start := l.pos
	length := strings.IndexByte(l.src[start+1:], '`')
	if length < 0 {
		l.report(diag.Diagnostic{
			Code:    diag.UnterminatedRawString,
			Message: "raw string literal is not closed",
			Primary: diag.Label{
				Span: source.Span{Start: start, End: start + 1},
				Text: "the raw string starts here and runs to the end of the file",
			},
			Help: []string{"add the closing backquote after the last character of the text"},
		})
		l.eofBad = true
		l.pos = len(l.src)
		l.emit(String, start, l.pos, true)
		return
	}
	l.pos = start + 1 + length + 1
	l.emit(String, start, l.pos, false)
}

func (l *lexer) runeLit() {
	start := l.pos
	l.pos++
	count := 0
	bad := false
	closed := false
	for !closed {
		c := l.byteAt(l.pos)
		if l.pos >= len(l.src) || c == '\n' {
			l.report(diag.Diagnostic{
				Code:    diag.InvalidRune,
				Message: "character literal is not closed",
				Primary: diag.Label{
					Span: source.Span{Start: start, End: start + 1},
					Text: "the literal starts here and is still open at the end of the line",
				},
				Help: []string{"a character literal is one character between single quotes, as `'a'`"},
			})
			bad = true
			break
		}
		switch c {
		case '\'':
			l.pos++
			closed = true
		case '\\':
			if !l.escape('\'') {
				bad = true
			}
			count++
		default:
			_, width := utf8.DecodeRuneInString(l.src[l.pos:])
			l.pos += width
			count++
		}
	}
	if closed && !bad && count != 1 {
		l.report(l.runeCountError(start, count))
		bad = true
	}
	l.emit(Rune, start, l.pos, bad)
}

func (l *lexer) runeCountError(start int, count int) diag.Diagnostic {
	span := source.Span{Start: start, End: l.pos}
	if count == 0 {
		return diag.Diagnostic{
			Code:    diag.InvalidRune,
			Message: "character literal is empty",
			Primary: diag.Label{Span: span, Text: "a character literal holds exactly one character"},
			Help:    []string{"an empty string is written `\"\"`"},
		}
	}
	d := diag.Diagnostic{
		Code:    diag.InvalidRune,
		Message: "character literal holds " + strconv.Itoa(count) + " characters",
		Primary: diag.Label{Span: span, Text: "a character literal holds exactly one character"},
	}
	inner := l.src[start+1 : l.pos-1]
	if strings.ContainsAny(inner, "\"\\") {
		d.Help = []string{"text of more than one character is a string, written between double quotes"}
	} else {
		d.Fixes = []diag.Fix{{
			Span:        span,
			Replacement: "\"" + inner + "\"",
			Text:        "text of more than one character is a string; use double quotes",
		}}
	}
	return d
}

// escape scans one escape sequence, which starts at the backslash under the cursor. The
// quote is the delimiter of the literal the sequence is in. It reports false if the
// sequence is wrong, or if the line ends right after the backslash, in which case the
// literal is not closed and its own message says so.
func (l *lexer) escape(quote byte) bool {
	start := l.pos
	l.pos++
	c := l.byteAt(l.pos)
	if l.pos >= len(l.src) || c == '\n' {
		return false
	}
	digits, base, limit := 0, 0, 0
	switch c {
	case 'a', 'b', 'f', 'n', 'r', 't', 'v', '\\', quote:
		l.pos++
		return true
	case '0', '1', '2', '3', '4', '5', '6', '7':
		digits, base, limit = 3, 8, 255
	case 'x':
		l.pos++
		digits, base, limit = 2, 16, 255
	case 'u':
		l.pos++
		digits, base, limit = 4, 16, unicode.MaxRune
	case 'U':
		l.pos++
		digits, base, limit = 8, 16, unicode.MaxRune
	default:
		_, width := utf8.DecodeRuneInString(l.src[l.pos:])
		l.pos += width
		l.report(unknownEscape(l.src[start:l.pos], source.Span{Start: start, End: l.pos}))
		return false
	}

	value := 0
	for i := 0; i < digits; i++ {
		digit := digitValue(l.byteAt(l.pos))
		if digit >= base {
			kind := "hexadecimal"
			if base == 8 {
				kind = "octal"
			}
			introducer := l.src[start : start+2]
			if base == 8 {
				introducer = "\\"
			}
			l.report(diag.Diagnostic{
				Code:    diag.InvalidEscape,
				Message: "escape sequence `" + l.src[start:l.pos] + "` is incomplete",
				Primary: diag.Label{
					Span: source.Span{Start: start, End: l.pos},
					Text: "`" + introducer + "` must be followed by " + strconv.Itoa(digits) + " " + kind + " digits",
				},
			})
			return false
		}
		value = value*base + digit
		l.pos++
	}
	text := l.src[start:l.pos]
	span := source.Span{Start: start, End: l.pos}
	if base == 8 && value > limit {
		l.report(diag.Diagnostic{
			Code:    diag.InvalidEscape,
			Message: "escape sequence `" + text + "` is out of range",
			Primary: diag.Label{Span: span, Text: "an octal escape stands for one byte, so it cannot exceed `\\377`"},
		})
		return false
	}
	if value > limit || value >= 0xD800 && value <= 0xDFFF && digits > 2 {
		l.report(diag.Diagnostic{
			Code:    diag.InvalidEscape,
			Message: "escape sequence `" + text + "` is not a Unicode code point",
			Primary: diag.Label{Span: span, Text: "code points end at U+10FFFF and exclude U+D800 to U+DFFF"},
		})
		return false
	}
	return true
}

func unknownEscape(text string, span source.Span) diag.Diagnostic {
	d := diag.Diagnostic{
		Code:    diag.InvalidEscape,
		Message: "unknown escape sequence `" + text + "`",
		Primary: diag.Label{Span: span, Text: "no escape sequence starts this way"},
	}
	switch text {
	case "\\'":
		d.Fixes = []diag.Fix{{Span: span, Replacement: "'", Text: "a single quote needs no backslash inside a string"}}
	case "\\\"":
		d.Fixes = []diag.Fix{{Span: span, Replacement: "\"", Text: "a double quote needs no backslash inside a character literal"}}
	default:
		d.Fixes = []diag.Fix{{Span: span, Replacement: "\\" + text, Text: "to write a backslash itself, double it"}}
	}
	return d
}

// digitValue returns the value of a hexadecimal digit, or 16 for any other byte.
func digitValue(c byte) int {
	switch {
	case c >= '0' && c <= '9':
		return int(c - '0')
	case c >= 'a' && c <= 'f':
		return int(c-'a') + 10
	case c >= 'A' && c <= 'F':
		return int(c-'A') + 10
	}
	return 16
}

// ---- numbers

func lower(c byte) byte {
	return c | ('x' - 'X')
}

func baseName(base int) string {
	switch base {
	case 2:
		return "binary"
	case 8:
		return "octal"
	case 16:
		return "hexadecimal"
	}
	return "decimal"
}

// digits scans a run of digits and underscores. It accepts every decimal digit, and the
// hexadecimal ones in base 16, so that a digit that is too large for the base becomes part
// of the literal and can be reported as such. It returns whether it saw a digit, whether
// it saw an underscore, and the offset of the first digit too large for the base.
func (l *lexer) digits(base int) (bool, bool, int, bool) {
	sawDigit, sawUnderscore := false, false
	invalid, hasInvalid := 0, false
	for l.pos < len(l.src) {
		c := l.src[l.pos]
		switch {
		case c == '_':
			sawUnderscore = true
		case isDecimal(c) || base == 16 && digitValue(c) < 16:
			sawDigit = true
			if digitValue(c) >= base && !hasInvalid {
				invalid, hasInvalid = l.pos, true
			}
		default:
			return sawDigit, sawUnderscore, invalid, hasInvalid
		}
		l.pos++
	}
	return sawDigit, sawUnderscore, invalid, hasInvalid
}

// number scans an integer, floating point or imaginary literal. A malformed literal is
// reported once, and still produces a token so that the parser sees a number there.
func (l *lexer) number() {
	start := l.pos
	base := 10
	prefix := byte(0) // 'x', 'o' or 'b' after a leading 0; '0' for a leading 0 alone
	sawDigit, sawUnderscore := false, false
	invalid, hasInvalid := 0, false
	problem := ""
	problemSpan := source.Span{}
	isFloat := false

	if l.src[l.pos] != '.' {
		if l.src[l.pos] == '0' {
			l.pos++
			switch lower(l.byteAt(l.pos)) {
			case 'x':
				l.pos++
				base, prefix = 16, 'x'
			case 'o':
				l.pos++
				base, prefix = 8, 'o'
			case 'b':
				l.pos++
				base, prefix = 2, 'b'
			default:
				base, prefix = 8, '0'
				sawDigit = true
			}
		}
		d, u, at, has := l.digits(base)
		sawDigit, sawUnderscore = sawDigit || d, sawUnderscore || u
		invalid, hasInvalid = at, has
	}

	if l.byteAt(l.pos) == '.' {
		isFloat = true
		if prefix == 'o' || prefix == 'b' {
			problem = "a " + baseName(base) + " literal cannot have a fractional part"
			problemSpan = source.Span{Start: l.pos, End: l.pos + 1}
		}
		l.pos++
		d, u, _, _ := l.digits(base)
		sawDigit, sawUnderscore = sawDigit || d, sawUnderscore || u
	}
	if !sawDigit && problem == "" {
		problem = "a " + baseName(base) + " literal needs at least one digit after `" + l.src[start:start+2] + "`"
		problemSpan = source.Span{Start: start, End: l.pos}
	}

	exponent := lower(l.byteAt(l.pos))
	if exponent == 'e' && prefix != 'x' || exponent == 'p' {
		at := l.pos
		l.pos++
		isFloat = true
		if l.byteAt(l.pos) == '+' || l.byteAt(l.pos) == '-' {
			l.pos++
		}
		d, u, _, _ := l.digits(10)
		sawUnderscore = sawUnderscore || u
		switch {
		case problem != "":
		case exponent == 'e' && prefix != 0 && prefix != '0':
			problem = "an `e` exponent is allowed only in decimal literals"
			problemSpan = source.Span{Start: at, End: l.pos}
		case exponent == 'p' && prefix != 'x':
			problem = "a `p` exponent is allowed only in hexadecimal literals"
			problemSpan = source.Span{Start: at, End: l.pos}
		case !d:
			problem = "the exponent has no digits"
			problemSpan = source.Span{Start: at, End: l.pos}
		}
	} else if prefix == 'x' && isFloat && problem == "" {
		problem = "a hexadecimal floating point literal needs a `p` exponent"
		problemSpan = source.Span{Start: start, End: l.pos}
	}

	kind := Int
	if isFloat {
		kind = Float
	}
	if l.byteAt(l.pos) == 'i' {
		l.pos++
		kind = Imaginary
	}
	text := l.src[start:l.pos]

	// A leading 0 makes an integer octal, but 08.5 and 09i are decimal.
	if problem == "" && hasInvalid && (kind == Int || prefix != '0') {
		problem = "`" + l.src[invalid:invalid+1] + "` is not " + article(base) + " " + baseName(base) + " digit"
		problemSpan = source.Span{Start: invalid, End: invalid + 1}
	}
	if problem == "" && sawUnderscore {
		if at, misplaced := misplacedUnderscore(text); misplaced {
			problem = "`_` may appear only between two digits, or right after a base prefix"
			problemSpan = source.Span{Start: start + at, End: start + at + 1}
		}
	}
	if problem != "" {
		d := diag.Diagnostic{
			Code:    diag.InvalidNumber,
			Message: "`" + text + "` is not a valid number",
			Primary: diag.Label{Span: problemSpan, Text: problem},
		}
		if prefix == '0' && hasInvalid && kind == Int {
			d.Notes = []string{"a leading `0` makes an integer literal octal"}
			d.Help = []string{"for a decimal number, remove the leading zeros; for an octal one, write `0o` and octal digits"}
		}
		l.report(d)
	}
	l.emit(kind, start, l.pos, problem != "")
}

func article(base int) string {
	if base == 8 {
		return "an"
	}
	return "a"
}

// misplacedUnderscore returns the index of an underscore that does not separate two digits.
func misplacedUnderscore(text string) (int, bool) {
	hex := false
	previous := byte('.') // '0' for a digit or a prefix, '_' for an underscore, '.' otherwise
	i := 0
	if len(text) >= 2 && text[0] == '0' {
		switch lower(text[1]) {
		case 'x':
			hex, previous, i = true, '0', 2
		case 'o', 'b':
			previous, i = '0', 2
		}
	}
	for ; i < len(text); i++ {
		c := text[i]
		switch {
		case c == '_':
			if previous != '0' {
				return i, true
			}
			previous = '_'
		case isDecimal(c) || hex && digitValue(c) < 16:
			previous = '0'
		default:
			if previous == '_' {
				return i - 1, true
			}
			previous = '.'
		}
	}
	if previous == '_' {
		return len(text) - 1, true
	}
	return 0, false
}
