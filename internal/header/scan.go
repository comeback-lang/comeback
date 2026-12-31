package header

import (
	"sort"
	"strconv"
	"strings"
)

// Scan is what the text of a header says about its names, with all that it includes and its macros
// expanded. clang decides what a name is; the text only says what the IR leaves out: which macros there
// are, to which enum a constant belongs, what the parameters of a function are called, and which names a
// program could have meant.
type Scan struct {
	macros map[string]macro
	tags   map[string]bool     // `struct stat`
	words  map[string]bool     // every name in the text
	enums  map[string]string   // the enum of a constant, as a program writes it, or nothing for one without a name
	params map[string][]string // the names of the parameters of a function, some of which may be empty
	others map[string]bool     // the functions, variables and types
	bodies map[string]string   // the functions with a body that others may call: Inline or Whole
	outer  map[string]bool     // every word of a declaration that stands in no brackets
	labels map[string][]string // the functions and variables with another name for the linker, by that name
	static map[string]bool     // the functions and variables that each file has for itself
	types  map[string]bool     // the names that `typedef` gives
	inside map[string]bool     // the functions and variables that a function of the header declares in its body
	odd    map[string]bool     // the functions that keep other registers than usual, behind the word for it: see keepsOther
	// changes has the macros that are never asked for: such as stand for something else wherever or whenever they are
	// read, by the place of the word in changing, and those with another reason (see WithExpanded).
	changes map[string]int
	// never has the pointers of which the header says that the function behind them never returns (see Never). "" is in it
	// where the text says so of something other than a function, and clang is asked what that is.
	never map[string]bool
	// numbered says that the name of a macro has a letter written with its number, as in `\u00e9`. A macro that names
	// it may write it in another way.
	numbered bool
}

// macro is what `#define` says.
type macro struct {
	params bool
	body   string
}

// token is a word, a number, a text or a sign of C.
type token struct {
	kind byte // 'a' for a word, '0' for a number, '"' for a text, and else the sign itself
	text string
	// body has the constants of an enum, where the sign is the `{` of one, and stands for all that is
	// between the brackets.
	body []string
}

// ReadText reads what clang writes for a header with `-E -dD`.
func ReadText(text string) Scan {
	s := Scan{macros: map[string]macro{}, tags: map[string]bool{}, words: map[string]bool{}, enums: map[string]string{}, params: map[string][]string{}, others: map[string]bool{}, bodies: map[string]string{}, outer: map[string]bool{}, labels: map[string][]string{}, static: map[string]bool{}, types: map[string]bool{}, inside: map[string]bool{}, odd: map[string]bool{}, changes: map[string]int{}, never: map[string]bool{}}
	statement := []token{} // of the declaration that is read, without what stands in its braces
	inside := []token{}    // what stands in the outermost braces
	depth := 0
	says := false // the declaration that is read says that something never returns
	for at := 0; at < len(text); {
		if text[at] == '#' && (at == 0 || text[at-1] == '\n') {
			end := lineEnd(text[at:])
			s.numbered = s.directive(text[at:at+end]) || s.numbered
			at += end
			continue
		}
		t, length := next(text[at:])
		at += length
		if t.kind == ' ' {
			continue
		}
		if t.kind == 'a' {
			s.words[t.text] = true
			switch t.text {
			case "noreturn", "__noreturn__":
				says = true
				if depth > 0 || ofPointer(statement) {
					s.never[""] = true
				}
			case "typeof", "__typeof__", "__typeof", "typeof_unqual":
				// The type of a function that never returns, as in `__typeof__(exit) *fail`.
				if depth == 0 || !opensBody(statement) {
					s.never[""] = true
				}
			}
		}
		switch {
		case t.kind == '{':
			depth++
			if depth == 1 {
				inside = []token{}
				continue
			}
		case t.kind == '}':
			depth = max(depth-1, 0)
			if depth == 0 {
				ends := opensBody(statement)
				statement = append(statement, token{kind: '{', body: constants(inside)})
				if !ends {
					// What a function declares in its body is its own.
					s.within(inside)
				}
				if ends {
					s.inBody(inside)
					s.declaration(statement)
					statement = []token{}
				}
				continue
			}
		case t.kind == ';' && depth == 0:
			if says && namesType(statement) {
				s.never[""] = true // the attribute may stand in front of `typedef`
			}
			says = false
			s.declaration(statement)
			statement = []token{}
			continue
		}
		if depth == 0 {
			statement = append(statement, t)
		} else {
			inside = append(inside, t)
		}
	}
	return s
}

// next returns the token at the start of a text and its length. What stands between tokens is one of kind
// ' '.
func next(text string) (token, int) {
	b := text[0]
	switch {
	case b == ' ' || b == '\n' || b == '\t' || b == '\r' || b == '\v' || b == '\f':
		return token{kind: ' '}, 1
	case b == '"' || b == '\'':
		for i := 1; i < len(text); i++ {
			if text[i] == '\\' {
				i++
			} else if text[i] == b {
				return token{kind: '"', text: text[:i+1]}, i + 1
			}
		}
		return token{kind: '"', text: text}, len(text)
	case b >= '0' && b <= '9' || b == '.' && len(text) > 1 && text[1] >= '0' && text[1] <= '9':
		end := 1
		for end < len(text) && (isWord(text[end]) || text[end] == '.' || (text[end] == '+' || text[end] == '-') && strings.IndexByte("eEpP", text[end-1]) >= 0) {
			end++
		}
		return token{kind: '0', text: text[:end]}, end
	case isWord(b) || b == '$':
		end := 1
		for end < len(text) && (isWord(text[end]) || text[end] == '$') {
			end++
		}
		if end < len(text) && text[end] == '"' && startsRaw(text[:end]) {
			if length := rawText(text[end:]); length > 0 {
				return token{kind: '"', text: text[:end+length]}, end + length
			}
		}
		return token{kind: 'a', text: text[:end]}, end
	}
	for _, d := range digraphs {
		if strings.HasPrefix(text, d.written) {
			return token{kind: d.sign, text: d.written}, len(d.written)
		}
	}
	return token{kind: b, text: text[:1]}, 1
}

// digraphs are other ways of C to write some signs.
var digraphs = []struct {
	written string
	sign    byte
}{{"<%", '{'}, {"%>", '}'}, {"<:", '['}, {":>", ']'}, {"%:", '#'}}

// tokensOf returns the tokens of a text, without what stands between them.
func tokensOf(text string) []token {
	tokens := []token{}
	for at := 0; at < len(text); {
		t, length := next(text[at:])
		at += length
		if t.kind != ' ' {
			tokens = append(tokens, t)
		}
	}
	return tokens
}

// startsRaw reports whether the quote behind a word begins a text in which nothing but its end means something:
// `R"x(...)x"`, which C has with the extensions of GNU.
func startsRaw(word string) bool {
	return word == "R" || word == "LR" || word == "uR" || word == "UR" || word == "u8R"
}

// rawText returns how long such a text is from its first quote on, or 0 where it is none.
func rawText(text string) int {
	open := strings.IndexByte(text, '(')
	if open < 0 {
		return 0
	}
	ends := ")" + text[1:open] + "\""
	at := strings.Index(text[open:], ends)
	if at < 0 {
		return 0
	}
	return open + at + len(ends)
}

// lineEnd returns where the line at the start of a text ends. One with `R"(...)"` in it may go on behind that.
func lineEnd(text string) int {
	end := strings.IndexByte(text, '\n')
	if end < 0 {
		return len(text)
	}
	if !strings.Contains(text[:end], "R\"") {
		return end
	}
	at := 0
	for at < len(text) && text[at] != '\n' {
		t, length := next(text[at:])
		if isQuote(text[at]) && strings.Contains(t.text, "\n") {
			length = 1 // no other text goes on
		}
		at += length
	}
	return at
}

func isQuote(b byte) bool {
	return b == '"' || b == '\''
}

// directive reads `#define NAME(params) body` and `#undef NAME`. It reports whether the name has a letter written with
// its number.
func (s Scan) directive(line string) bool {
	word, rest, _ := strings.Cut(strings.TrimPrefix(line, "#"), " ")
	end := 0
	for end < len(rest) && (isWord(rest[end]) || rest[end] == '$') {
		end++
	}
	name := rest[:end]
	if parts := strings.Fields(rest); word == "pragma" && len(parts) == 3 && parts[0] == "redefine_extname" {
		s.label(parts[2], parts[1])
	}
	if word != "define" && word != "undef" {
		return false
	}
	switch {
	case name == "" || end < len(rest) && rest[end] == '\\':
		return true
	case word == "define":
		s.macros[name] = macro{params: strings.HasPrefix(rest[end:], "("), body: strings.TrimSpace(rest[end:])}
		s.words[name] = true
	default:
		delete(s.macros, name)
	}
	return false
}

// closes reports whether a text has its end.
func closes(text string) bool {
	if !isQuote(text[0]) {
		return true // `R"(...)"` is read as a text only with its end
	}
	for i := 1; i < len(text); i++ {
		if text[i] == '\\' {
			i++
		} else if text[i] == text[0] {
			return true
		}
	}
	return false
}

// WithMacros returns the scan with the macros that there are at the end of the header, as clang writes them with
// `-E -dM`.
func (s Scan) WithMacros(text string) Scan {
	last := ReadText(text)
	s.macros, s.numbered = last.macros, last.numbered
	return s
}

// finished reports whether what a macro stands for closes each bracket that it opens and no other one, and ends no
// declaration: in a file that asks for it, it would else change what the lines behind it mean. The second result is
// whether it is one thing, and no list with commas.
func finished(tokens []token) (bool, bool) {
	open, single := "", true
	for _, t := range tokens {
		switch t.kind {
		case '(', '[', '{':
			open += string(rune(t.kind))
		case ')', ']', '}':
			last := len(open) - 1
			if last < 0 || open[last] != "([{"[strings.IndexByte(")]}", t.kind)] {
				return false, single
			}
			open = open[:last]
		case ';':
			if !strings.Contains(open, "{") {
				return false, single
			}
		case ',':
			single = single && len(open) > 0
		case '#':
			return false, single
		}
	}
	return len(open) == 0, single
}

// needsClang reports whether the text of a macro, and of those that it names, leaves open whether it stands for the
// same everywhere, or whether it ends. clang then writes it out (see Expand).
func (s Scan) needsClang(n Name) bool {
	if n.Tag || n.Given {
		return false
	}
	needs, _ := s.look(n.C)
	return needs || s.numbered
}

// look reads the text of a macro and of each one that it names, and those that these name. The second result has the
// places in changing of the words there that change. A macro that puts two words together may make any name.
func (s Scan) look(name string) (bool, []int) {
	needs, words := false, []int{}
	if s.macros[name].params {
		return needs, words // without brackets behind it, it stands for itself
	}
	seen, names := map[string]bool{name: true}, []string{name}
	calls, comma := false, false
	for at := 0; at < len(names); at++ {
		m, is := s.macros[names[at]]
		if !is {
			continue
		}
		body := m.body
		if m.params {
			body = body[strings.IndexByte(body, ')')+1:]
		}
		calls = calls || m.params
		tokens := tokensOf(body)
		signs := []token{}
		for i, t := range tokens {
			comma = comma || t.kind == ','
			if t.kind != '#' || !m.params || i > 0 && tokens[i-1].kind == '#' {
				signs = append(signs, t) // a single `#` in front of a parameter makes a text of it
			}
			needs = needs || t.kind == '\\' || t.text == "_Pragma" || t.kind == '"' && !closes(t.text)
			// Only clang knows which signs belong to a name. A blank that does not break stands between two.
			needs = needs || (t.kind == 'a' || t.kind == '0') && strings.IndexFunc(t.text, outside) >= 0
			if t.kind != 'a' || seen[t.text] {
				continue
			}
			seen[t.text] = true
			names = append(names, t.text)
			for place, c := range changing {
				if c.word == t.text {
					needs = true
					words = append(words, place)
				}
			}
		}
		ends, single := finished(signs)
		needs = needs || !ends || !single
	}
	// A comma in what a macro is given may stand outside of brackets once the macro has done its work.
	return needs || calls && comma, words
}

// outside reports whether a sign is none of ASCII.
func outside(r rune) bool { return r >= 0x80 }

// knows reports whether a name is one of a macro, a constant or a declaration, and not only of a field or a parameter.
func (s Scan) knows(name string) bool {
	_, isMacro := s.macros[name]
	_, isConstant := s.enums[name]
	return isMacro || isConstant || s.others[name] || s.outer[name]
}

// opensBody reports whether the braces behind a declaration hold the body of a function.
func opensBody(statement []token) bool {
	depth := 0
	for i := len(statement) - 1; i >= 0; i-- {
		switch statement[i].kind {
		case ')':
			depth++
		case '(':
			depth--
			if depth == 0 && i > 0 && statement[i-1].kind == 'a' && !isAttribute(statement[i-1].text) {
				return statement[0].text != "typedef" && !isTagWord(statement[i-1].text)
			}
		case '=':
			return false
		}
	}
	return false
}

func isTagWord(word string) bool {
	return word == "struct" || word == "union" || word == "enum"
}

// isAttribute reports whether a word is one behind which brackets say more about a declaration.
func isAttribute(word string) bool {
	switch word {
	case "__attribute__", "__attribute", "__asm__", "__asm", "asm", "__declspec", "_Alignas", "__alignas", "alignas", "__typeof__", "__typeof", "typeof", "_Static_assert", "static_assert", "__extension__", "_Atomic":
		return true
	}
	return false
}

// bare returns the tokens of a declaration without attributes and what stands in their brackets.
func bare(statement []token) []token {
	out := []token{}
	for i := 0; i < len(statement); i++ {
		t := statement[i]
		if t.kind != 'a' || !isAttribute(t.text) {
			out = append(out, t)
			continue
		}
		if i+1 >= len(statement) || statement[i+1].kind != '(' {
			continue
		}
		if strings.Contains(t.text, "typeof") {
			// It stands for a type.
			out = append(out, token{kind: 'a', text: "int"})
		}
		depth := 0
		for i++; i < len(statement); i++ {
			if statement[i].kind == '(' {
				depth++
			} else if statement[i].kind == ')' {
				if depth--; depth == 0 {
					break
				}
			}
		}
	}
	return out
}

// constants returns the names in the braces of an enum: each is the first word, or stands behind a comma.
func constants(inside []token) []string {
	names := []string{}
	depth, first := 0, true
	for _, t := range inside {
		switch {
		case t.kind == '(' || t.kind == '[' || t.kind == '{':
			depth++
		case t.kind == ')' || t.kind == ']' || t.kind == '}':
			depth--
		case t.kind == ',' && depth == 0:
			first = true
			continue
		case t.kind == 'a' && first && depth == 0:
			names = append(names, t.text)
		}
		first = false
	}
	return names
}

// within reads the structs, unions and enums that are declared between the braces of another one.
func (s Scan) within(inside []token) {
	for i, t := range inside {
		if t.kind != 'a' || !isTagWord(t.text) {
			continue
		}
		open := headEnd(inside, i+1)
		head := bare(fromTo(inside, i+1, open))
		of := ""
		if len(head) > 0 && head[0].kind == 'a' {
			s.tags[t.text+" "+head[0].text] = true
			of = "enum_" + head[0].text
		}
		if t.text != "enum" || open == len(inside) || inside[open].kind != '{' {
			continue
		}
		end, depth := open, 0
		for ; end < len(inside); end++ {
			if inside[end].kind == '{' {
				depth++
			} else if inside[end].kind == '}' {
				if depth--; depth == 0 {
					break
				}
			}
		}
		for _, name := range constants(fromTo(inside, open+1, end)) {
			s.enums[name] = of
		}
	}
}

// headEnd returns where the tokens end that stand between the word `struct`, `union` or `enum` and what is declared
// with it: at the brace that opens, or where something else begins.
func headEnd(inside []token, from int) int {
	depth := 0
	for i := from; i < len(inside); i++ {
		switch inside[i].kind {
		case '(':
			depth++
		case ')':
			depth--
		}
		if depth < 0 || inside[i].kind == '{' || inside[i].kind == ';' || depth == 0 && (inside[i].kind == ',' || inside[i].kind == '=') {
			return i
		}
	}
	return len(inside)
}

// fromTo returns a copy of a part of some tokens.
func fromTo(tokens []token, from int, to int) []token {
	out := []token{}
	for i := from; i < to && i < len(tokens); i++ {
		out = append(out, tokens[i])
	}
	return out
}

// declaration reads one declaration that stands in no braces.
func (s Scan) declaration(whole []token) {
	d := bare(whole)
	if len(d) == 0 {
		return
	}
	name := declared(d)
	depth := 0
	inline, static, extern := false, false, false
	for _, t := range d {
		if depth == 0 {
			// A word in the brackets of a parameter, as in `int x[static 4]`, says nothing about the function.
			inline = inline || t.text == "inline" || t.text == "__inline" || t.text == "__inline__"
			static, extern = static || t.text == "static", extern || t.text == "extern"
		}
		switch {
		case t.kind == '(' || t.kind == '[':
			depth++
		case t.kind == ')' || t.kind == ']':
			depth--
		case t.kind == 'a' && depth == 0:
			s.outer[t.text] = true
		}
	}
	for i, t := range d {
		if t.kind != 'a' || !isTagWord(t.text) || i+1 == len(d) {
			continue
		}
		of, behind := "", d[i+1]
		if behind.kind == 'a' {
			s.tags[t.text+" "+behind.text] = true
			of = t.text + "_" + behind.text
			if i+2 == len(d) {
				continue
			}
			behind = d[i+2]
		} else if d[0].text == "typedef" {
			of = Writable(name)
		}
		for k := i + 1; behind.kind == ':' && k < len(d); k++ {
			// The type of its members stands before them.
			if d[k].kind == '{' {
				behind = d[k]
			}
		}
		if t.text == "enum" && behind.kind == '{' {
			for _, constant := range behind.body {
				s.enums[constant] = of
			}
		}
	}
	for i, one := range s.declarators(whole) {
		// Behind a comma there is a name of its own, with what the first word says of all of them.
		own := name
		if i > 0 {
			own = declared(bare(one))
		}
		if own != "" {
			s.declares(own, one, d, static)
		}
	}
	if name == "" {
		return
	}
	if d[len(d)-1].kind == '{' {
		if inline && !extern && !static {
			s.bodies[name] = Inline
		} else if !static {
			s.bodies[name] = Whole
		}
	}
}

// declares notes what a declaration says of one of the names that it declares. one has the tokens of this name, and all
// those of the whole declaration without attributes.
func (s Scan) declares(name string, one []token, all []token, static bool) {
	s.others[name] = true
	s.static[name] = s.static[name] || static
	depth, isType := 0, false
	for _, t := range all {
		switch {
		case t.kind == '(' || t.kind == '[':
			depth++
		case t.kind == ')' || t.kind == ']':
			depth--
		case t.text == "typedef" && depth == 0:
			isType = true
		}
	}
	s.types[name] = s.types[name] || isType
	for _, t := range one {
		if word := strings.Trim(t.text, "_"); word == callerSavesNone || word == calleeSavesNone {
			s.odd[word+" "+name] = true
		}
	}
	if label := labelOf(one); label != "" {
		s.label(label, name)
	}
	d := bare(one)
	for i, t := range d {
		if t.kind == 'a' && t.text == name && i+1 < len(d) && d[i+1].kind == '(' && !isType {
			s.params[name] = parameters(fromTo(d, i+2, len(d)))
			break
		}
	}
}

// label notes that something of the header has another name for the linker.
func (s Scan) label(label string, name string) {
	named := s.labels[label]
	for _, known := range named {
		if known == name {
			return
		}
	}
	named = append(named, name)
	s.labels[label] = named
}

// otherOf returns what else of the header has a name for the linker than the function of that name, if anything has.
func (s Scan) otherOf(label string, name string) string {
	for _, other := range s.labels[label] {
		if other != name {
			return other
		}
	}
	return ""
}

// The attributes of functions that keep other registers than usual. The IR says nothing of them where a function is
// only declared.
const (
	callerSavesNone = "no_caller_saved_registers" // it keeps all of them, and who calls it counts on that
	calleeSavesNone = "no_callee_saved_registers" // it keeps none of them, and who calls it has to know that
)

// keepsOther reports whether a function keeps other registers than whoever calls it takes for granted: C, where the
// program has the function, and else the program.
func (s Scan) keepsOther(name string, ofProgram bool) bool {
	if ofProgram {
		return s.odd[callerSavesNone+" "+name]
	}
	return s.odd[calleeSavesNone+" "+name]
}

// declarators returns the parts of a declaration between the commas that stand in no brackets: one for each name. What
// stands behind the brackets of `int f(n, m) int n, m;` are the types of the parameters, and no names of the file.
func (s Scan) declarators(whole []token) [][]token {
	parts := [][]token{}
	depth, from := 0, 0
	d := bare(whole)
	for i, t := range d {
		switch {
		case t.kind == '(' || t.kind == '[':
			depth++
		case t.kind == ')' || t.kind == ']':
			depth--
		case t.kind == 'a' && depth == 0 && i > 0 && d[i-1].kind == ')' && s.beginsType(t.text):
			parts = append(parts, fromTo(whole, 0, len(whole)))
			return parts
		}
	}
	depth = 0
	for i, t := range whole {
		switch {
		case t.kind == '(' || t.kind == '[':
			depth++
		case t.kind == ')' || t.kind == ']':
			depth--
		case t.kind == ',' && depth == 0:
			parts = append(parts, fromTo(whole, from, i))
			from = i + 1
		}
	}
	parts = append(parts, fromTo(whole, from, len(whole)))
	return parts
}

// inBody notes the functions and variables of other files that a function declares in its body. No line behind the
// header can ask for one, and the linker knows it all the same.
func (s Scan) inBody(body []token) {
	own := map[string]bool{} // the types that the body names for itself
	from := 0
	for i, t := range body {
		if t.kind != ';' && t.kind != '{' && t.kind != '}' {
			continue
		}
		whole := behindLabels(fromTo(body, from, i))
		from = i + 1
		first := bare(whole)
		if len(first) < 2 || !s.beginsType(first[0].text) && !own[first[0].text] || saysInFront(first, "static") {
			continue // a statement, or what the function has for itself
		}
		names := saysInFront(first, "typedef")
		for k, one := range s.declarators(whole) {
			d := bare(one)
			name := declared(d)
			if names {
				own[name] = true
				continue
			}
			if name == "" || !saysInFront(first, "extern") && !declaresFunction(d, name, k == 0) {
				continue
			}
			s.inside[name] = true
			if label := labelOf(one); label != "" {
				s.label(label, name)
			}
		}
	}
}

// behindLabels returns a statement without the labels in front of it: `again:`, `case 1:` and `default:`.
func behindLabels(whole []token) []token {
	for len(whole) > 2 && whole[0].kind == 'a' {
		end := 1
		for whole[0].text == "case" && end < len(whole) && whole[end].kind != ':' {
			end++
		}
		if end >= len(whole) || whole[end].kind != ':' {
			break
		}
		whole = fromTo(whole, end+1, len(whole))
	}
	return whole
}

// saysInFront reports whether a word like `extern` stands in front of what a declaration declares: `const extern int n`.
func saysInFront(d []token, word string) bool {
	for _, t := range d {
		if t.kind != 'a' || !isSpecifier(t.text) {
			break
		}
		if t.text == word {
			return true
		}
	}
	return false
}

// declaresFunction reports whether a declaration in a body, without the word `extern`, is one of a function: `int
// f(int)`, where `int x = f(1)` is one of a variable. first says that the type stands in front of the name.
func declaresFunction(d []token, name string, first bool) bool {
	k := 0
	if first {
		k = 1
	}
	for k < len(d) && d[k].text != name && (d[k].kind == 'a' || d[k].kind == '*') {
		k++
	}
	return k+1 < len(d) && d[k].kind == 'a' && d[k].text == name && d[k+1].kind == '('
}

// beginsType reports whether a word begins a type, or a declaration in front of one.
func (s Scan) beginsType(word string) bool {
	switch word {
	case "__int128", "__int128_t", "__uint128_t", "_BitInt", "_Float16", "_Float32", "_Float64", "_Float128", "_Float32x", "_Float64x",
		"__float128", "__float80", "__fp16", "__bf16", "_Decimal32", "_Decimal64", "_Decimal128", "__builtin_va_list":
		return true
	}
	return isSpecifier(word) || s.types[word]
}

// labelOf returns the name for the linker that a declaration gives with `__asm__("name")`, or the one that `weakref`
// stands for, which may be written in several texts one after the other, and "" where there is none.
func labelOf(whole []token) string {
	for i, t := range whole {
		switch t.text {
		case "__asm__", "__asm", "asm", "weakref", "__weakref__":
		default:
			continue
		}
		if i+1 == len(whole) || whole[i+1].kind != '(' {
			continue
		}
		label := ""
		for _, part := range fromTo(whole, i+2, len(whole)) {
			if part.kind != '"' {
				break
			}
			text := strings.Trim(part.text, "\"")
			if read, err := strconv.Unquote(part.text); err == nil {
				text = read // it may have `\x77` in it
			}
			label += text
		}
		return label
	}
	return ""
}

// declared returns the name that a declaration declares, the first one of several: the word before the
// first bracket that holds parameters, the one behind the star in `(*name)`, or else the last one before
// an array, a comma or the end.
func declared(d []token) string {
	last := ""
	for i, t := range d {
		switch t.kind {
		case 'a':
			if i > 0 && d[i-1].kind == 'a' && isTagWord(d[i-1].text) || isSpecifier(t.text) {
				continue
			}
			last = t.text
		case '(':
			// The brackets of the parameters begin with a type, those of `(*name)` with the star.
			stars := i + 1
			for stars < len(d) && (stars > i+1 || d[stars].kind != 'a') && (d[stars].kind == '*' || d[stars].kind == '^' || d[stars].kind == 'a' && isSpecifier(d[stars].text)) {
				stars++
			}
			if stars > i+1 && stars < len(d) && d[stars].kind == 'a' {
				return d[stars].text
			}
			if last != "" {
				return last
			}
		case '[', ',', '=', ':':
			if last != "" {
				return last
			}
		}
	}
	return last
}

// isSpecifier reports whether a word of C says something about a declaration and is never its name.
func isSpecifier(word string) bool {
	switch word {
	case "typedef", "extern", "static", "inline", "__inline", "__inline__", "_Noreturn", "_Thread_local", "__thread", "register", "auto",
		"const", "__const", "volatile", "__volatile", "__volatile__", "restrict", "__restrict", "__restrict__", "signed", "__signed", "__signed__", "unsigned", "void", "char", "short", "int", "long",
		"float", "double", "_Bool", "_Complex", "__complex", "__complex__", "struct", "union", "enum", "_Nonnull", "_Nullable", "_Null_unspecified", "__block", "__unused":
		return true
	}
	return false
}

// parameters returns the names of the parameters that stand in the brackets of a function, up to the
// bracket that closes them. A parameter without a name has an empty one.
func parameters(list []token) []string {
	names := []string{}
	part := []token{}
	depth := 0
	for _, t := range list {
		switch {
		case t.kind == '(' || t.kind == '[':
			depth++
		case t.kind == ')' && depth == 0:
			names = append(names, parameter(part))
			return names
		case t.kind == ')' || t.kind == ']':
			depth--
		case t.kind == ',' && depth == 0:
			names = append(names, parameter(part))
			part = []token{}
			continue
		}
		part = append(part, t)
	}
	return names
}

func parameter(part []token) string {
	words := 0
	for _, t := range part {
		if t.kind == 'a' && t.text != "const" && t.text != "__const" && t.text != "restrict" && t.text != "__restrict" && t.text != "volatile" {
			words++
		}
		if t.kind == '*' || t.kind == '(' {
			words++
		}
	}
	name := declared(part)
	if words < 2 || len(part) > 0 && name == part[0].text {
		// `int`, or the name of a type alone.
		return ""
	}
	if len(part) > 1 && part[len(part)-1].kind == '*' {
		return ""
	}
	return name
}

// The ways in which a header gives a body to a function that other files may call: with `inline` alone, where C
// asks for one file that has the function for all others, and else for every file that includes the header.
const (
	Inline = "inline"
	Whole  = "whole"
)

// Body returns in which of these ways a header gives a function its body, and nothing where it does not.
func (s Scan) Body(name string) string {
	return s.bodies[name]
}

// Near returns the names of the header, for the search of the one that a program could have meant: as the
// program writes them, in their order. Names that comeback cannot write are left out.
func (s Scan) Near() []string {
	all := []string{}
	for _, list := range [][]string{keys(s.others), keys(s.enums), keys(s.macros)} {
		for _, name := range list {
			all = append(all, Writable(name))
		}
	}
	for _, name := range keys(s.tags) {
		all = append(all, strings.ReplaceAll(name, " ", "_"))
	}
	sort.Strings(all)
	names := []string{}
	for i, name := range all {
		if !strings.HasPrefix(name, "__") && isName(name) && (i == 0 || all[i-1] != name) {
			names = append(names, name)
		}
	}
	return names
}

// keys returns the keys of a map in their order.
func keys[T any](m map[string]T) []string {
	list := []string{}
	for key := range m {
		list = append(list, key)
	}
	sort.Strings(list)
	return list
}
