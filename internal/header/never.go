package header

import (
	"sort"
	"strconv"
	"strings"
)

// A header may say of the function behind a pointer that it never returns, as it does of a function:
//
//	void each(int n, __attribute__((noreturn)) void (*fail)(int));
//
// C then has no code behind the call. The IR says nothing of it. The words of a message of clang do, which has the type
// of an expression with every typedef in it written out. So where the text of a header says that something never returns
// which is no function itself, clang is asked for a value of each such type in a place where none can stand. Few headers
// do that, and no other pays for it.
//
// A pointer is named by the way that leads to it, from a function by its name in C or from a field of a struct,
// `struct_ops.fail`: `(1)` goes on to the second parameter of the function that is reached, `()` to what it returns, `[]`
// to an element of an array, and `*` to what a pointer leads to.

// ofPointer reports whether an attribute that is read now is about something else than the function that the declaration
// is of: a parameter, or a name for a type. statement has what stands before it.
func ofPointer(statement []token) bool {
	depth, at := 0, -1 // at is the depth at which an `__attribute__` stands that is not at its end
	for _, t := range statement {
		switch {
		case t.kind == '(':
			depth++
		case t.kind == ')':
			if depth--; depth == at {
				at = -1
			}
		case t.text == "typedef" && depth == 0:
			return true
		case t.text == "__attribute__" || t.text == "__attribute":
			at = depth
		}
	}
	return at > 0 || at < 0 && depth > 0
}

// namesType reports whether a declaration gives a type a name.
func namesType(statement []token) bool {
	for _, t := range statement {
		if t.text == "typedef" {
			return true
		}
	}
	return false
}

// AsksNever reports whether a header may have such pointers.
func (s Scan) AsksNever() bool { return s.never[""] }

// NeverGiven is a question for the type of an expression of C, or, without a name, a line of C that stands between
// questions.
type NeverGiven struct {
	of string // the function or the field
	c  string // the expression
}

// Nevers returns the questions about the functions and the structs that a program gets of a header, and about functions
// that it declares itself, by their names for the linker, which have a `=` before them in the ways. ir is what clang made of the
// asking file.
func Nevers(names []Name, byHand []string, ir string, refused map[int]bool, s Scan, label string) []NeverGiven {
	w := write(names, ir, refused, s, label)
	list := []NeverGiven{}
	for i, n := range names {
		number := ours + "a" + strconv.Itoa(i)
		if w.facts.at(w.plain(w.typeBehind(number), true)).kind == "DISubroutineType" {
			list = append(list, NeverGiven{of: n.Written, c: "&(" + n.C + ")"})
		}
	}
	undone := map[string]bool{}
	// undo takes the macros of the header away that have the name of something which is asked for.
	undo := func(c string) {
		for _, word := range wordsOf(c) {
			if _, isMacro := s.macros[word]; isMacro && !undone[word] {
				undone[word] = true
				list = append(list, NeverGiven{c: "#undef " + word})
			}
		}
	}
	for _, symbol := range byHand {
		for _, name := range s.linkedAs(symbol, w.facts.apple) {
			undo(name)
			list = append(list, NeverGiven{of: "=" + symbol, c: "&(" + name + ")"})
		}
	}
	said := w.namesInC()
	for id := range w.facts.nodes {
		if said[id] == "" || w.called[id] == "" {
			continue
		}
		for _, field := range w.fielded[w.called[id]] {
			c := "&((" + said[id] + " *)0)->" + field[1]
			undo(c)
			list = append(list, NeverGiven{of: w.called[id] + "." + field[0], c: c})
		}
	}
	return list
}

// linkedAs returns what the header calls the functions that the linker knows by a name: that name itself, unless each file has
// the function for itself or it has another name for the linker, and those that are given this one.
func (s Scan) linkedAs(symbol string, apple bool) []string {
	label, names, own := symbol, []string{}, s.words[symbol] && !s.static[symbol]
	if apple {
		label = "_" + symbol // as the linker of macOS knows it, which a header writes out
	}
	labels := []string{}
	for other := range s.labels {
		labels = append(labels, other)
	}
	sort.Strings(labels)
	for _, other := range labels {
		for _, name := range s.labels[other] {
			own = own && (name != symbol || other == label)
			if other == label && name != symbol && !s.static[name] {
				names = append(names, name)
			}
		}
	}
	if own {
		names = append(names, symbol)
	}
	return names
}

// AskNever returns the file of C that asks them, each on a line of its own from the first one returned on.
func AskNever(include string, list []NeverGiven) (string, int) {
	var b strings.Builder
	b.WriteString(Alone(include) + "struct " + ours + "none { int x; };\nvoid " + ours + "types(void) {\n")
	first := strings.Count(b.String(), "\n") + 1
	for i, n := range list {
		if n.of == "" {
			b.WriteString(n.c + "\n")
			continue
		}
		b.WriteString("struct " + ours + "none " + ours + "n" + strconv.Itoa(i) + " = " + n.c + ";\n")
	}
	b.WriteString("}\n")
	return b.String(), first
}

// WithNever returns the scan with what clang answered, for each question by its place in the list.
func (s Scan) WithNever(list []NeverGiven, answers map[int]string) Scan {
	found := map[string]bool{}
	for key := range s.never {
		found[key] = true
	}
	for i, n := range list {
		text := answers[i]
		// `... of incompatible type 'handler' (aka 'void (*)(int) __attribute__((noreturn))')`
		if at := strings.LastIndex(text, "(aka '"); at >= 0 {
			text = text[at+len("(aka '"):]
		} else if at := strings.LastIndex(text, "type '"); at >= 0 {
			text = text[at+len("type '"):]
		}
		text = text[:max(strings.LastIndexByte(text, '\''), 0)]
		// The question is for the address, so a pointer stands around the type.
		if x, _ := readShape(text, 0); n.of != "" && x.kind == '*' {
			within := x.to[0]
			if within.kind == '(' {
				within.never = false // the function itself is no pointer
				within.behind(n.of, found)
			} else {
				within.ends(n.of, found)
			}
		}
	}
	s.never = found
	return s
}

// A shape is what clang writes of a type: a pointer, an array, a function, or anything else.
type shape struct {
	kind  byte    // '*', '[', '(' or 0
	to    []shape // what a pointer leads to, what an array has, what a function returns
	takes []shape // the parameters of a function
	never bool    // the function never returns
}

// ends puts the ways to all pointers in a type into found behind which a function never returns. way leads to the type.
func (x shape) ends(way string, found map[string]bool) {
	switch x.kind {
	case '[':
		x.to[0].ends(way+"[]", found)
	case '*':
		if x.to[0].kind != '(' {
			x.to[0].ends(way+"*", found)
			return
		}
		if x.to[0].never {
			found[way] = true
		}
		x.to[0].behind(way, found)
	}
}

// behind does the same for what a function takes and returns.
func (x shape) behind(way string, found map[string]bool) {
	for i, one := range x.takes {
		one.ends(way+"("+strconv.Itoa(i)+")", found)
	}
	x.to[0].ends(way+"()", found)
}

// readShape reads a type from a place in what clang writes, and returns the place behind it. A type is written around the
// name that something of it would have: `void (*(*)(int))(void)` is a pointer to a function that takes an `int` and returns a
// pointer to another function.
func readShape(text string, at int) (shape, int) {
	base, word := shape{}, ""
	for at < len(text) {
		switch b := text[at]; {
		case isWord(b) || b == '$':
			from := at
			for at < len(text) && (isWord(text[at]) || text[at] == '$') {
				at++
			}
			word = text[from:at]
		case b == '(' && (word == "_Atomic" || word == "_BitInt" || word == "__attribute__" || strings.HasPrefix(word, "typeof") || word == "struct" || word == "union" || word == "enum"):
			if word == "_Atomic" {
				base, _ = readShape(text[:closing(text, at)], at+1)
			}
			at = behindUnnamed(text, at)
			word = ""
		case b == ' ':
			at++
		default:
			return aroundName(text, at, base)
		}
	}
	return base, at
}

// behindUnnamed returns the place behind the brackets that begin at a place. `struct (unnamed at a.h:3:1)` has the path of a file in
// them, which may have brackets of its own: they end behind the first two numbers after a colon.
func behindUnnamed(text string, at int) int {
	within := strings.Index(text[at:], " at ")
	if !strings.HasPrefix(text[at:], "(unnamed") && !strings.HasPrefix(text[at:], "(anonymous") || within < 0 {
		return closing(text, at) + 1
	}
	number := func(i int) int { // the place behind `:` and a number, or -1
		if i >= len(text) || text[i] != ':' || i+1 >= len(text) || text[i+1] < '0' || text[i+1] > '9' {
			return -1
		}
		for i++; i < len(text) && text[i] >= '0' && text[i] <= '9'; {
			i++
		}
		return i
	}
	for i := at + within; i < len(text); i++ {
		if line := number(i); line > 0 {
			if column := number(line); column > 0 && column < len(text) && text[column] == ')' {
				return column + 1
			}
		}
	}
	return closing(text, at) + 1
}

// aroundName reads what stands around the name, for something that is made of the type base.
func aroundName(text string, at int, base shape) (shape, int) {
	for at < len(text) {
		switch b := text[at]; {
		case b == '*' || b == '^':
			base = shape{kind: '*', to: []shape{base}}
			at++
		case b == ' ':
			at++
		case isWord(b):
			at = behindWord(text, at) // `const`, or an attribute
		case b == '(' && at+1 < len(text) && (text[at+1] == '*' || text[at+1] == '^' || text[at+1] == '_' && strings.HasPrefix(text[at+1:], "__attribute__")):
			inner, end := at+1, closing(text, at)
			base, at = behindName(text, end+1, base)
			made, _ := aroundName(text[:min(end, len(text))], inner, base)
			return made, at
		default:
			return behindName(text, at, base)
		}
	}
	return base, at
}

// behindName reads what stands behind the name: the parameters of a function, or the lengths of arrays.
func behindName(text string, at int, base shape) (shape, int) {
	for at < len(text) && text[at] == ' ' {
		at++
	}
	if at >= len(text) {
		return base, at
	}
	switch text[at] {
	case '[':
		end := closing(text, at) + 1
		elem, behind := behindName(text, end, base)
		return shape{kind: '[', to: []shape{elem}}, behind
	case '(':
		made := shape{kind: '(', to: []shape{base}}
		for at++; at < len(text) && text[at] != ')'; {
			if text[at] == ',' || text[at] == '.' {
				at++
				continue
			}
			one, behind := readShape(text, at)
			if behind == at {
				return shape{}, len(text)
			}
			made.takes = append(made.takes, one)
			at = behind
		}
		for at++; at < len(text); {
			if text[at] == ' ' {
				at++
				continue
			}
			if !isWord(text[at]) {
				break
			}
			end := behindWord(text, at)
			for _, word := range wordsOf(text[at:end]) {
				made.never = made.never || word == "noreturn"
			}
			at = end
		}
		return made, at
	}
	return base, at
}

// behindWord returns the place behind a word, and behind the brackets of an attribute.
func behindWord(text string, at int) int {
	from := at
	for at < len(text) && isWord(text[at]) {
		at++
	}
	if text[from:at] == "__attribute__" && at < len(text) && text[at] == '(' {
		return closing(text, at) + 1
	}
	return at
}

// closing returns the place of the bracket that ends what the one at a place begins, or the last place of the text.
func closing(text string, at int) int {
	depth := 0
	for i := at; i < len(text); i++ {
		switch text[i] {
		case '(', '[':
			depth++
		case ')', ']':
			if depth--; depth == 0 {
				return i
			}
		}
	}
	return max(len(text)-1, 0)
}

// NeverGiven returns the pointers of which a header says that the function behind them never returns, each by the way that
// leads to it.
func (s Scan) NeverGiven() []string {
	found := []string{}
	for _, way := range keys(s.never) {
		if way != "" {
			found = append(found, way)
		}
	}
	return found
}
