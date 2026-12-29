package emit

import "strings"

// A call and the definition of the function that it names have to agree on the types of what they
// pass and of what comes back. LLVM does not hold them to that: a pointer has no type there, and a
// call that disagrees is simply undefined, so the program would read what is not there. The emitter
// asks one place how a function is called (see signature.go), and this is the net under it: once a
// module is written, each call that names a function is compared with the definition or the
// declaration that the module has for that name, the support routines included.
//
// A call through a pointer names none. What stands behind those is held to the signature of its type
// where a function value and a method table are made (see standsFor).

// A form is how a function is called: the type of the result and the types of the parameters.
type form struct {
	result string
	params []string
	more   bool // it takes any number of arguments after those
}

func (f form) String() string {
	list := strings.Join(f.params, ", ")
	if f.more {
		list = strings.TrimPrefix(list+", ...", ", ")
	}
	return f.result + "(" + list + ")"
}

// agrees reports whether a call of the form of other may be made of a function with this one.
func (f form) agrees(call form) bool {
	if f.result != call.result || len(call.params) < len(f.params) || len(call.params) > len(f.params) && !f.more {
		return false
	}
	for i, p := range f.params {
		if p != call.params[i] {
			return false
		}
	}
	return true
}

// disagreement returns what is wrong with the first call of a module that does not agree with the
// function it names, or nothing.
func disagreement(module string) string {
	known := map[string]form{}
	for rest := module; rest != ""; {
		line := ""
		line, rest, _ = strings.Cut(rest, "\n")
		if head, ok := strings.CutPrefix(line, "define "); ok {
			name, f := formOf(head)
			known[name] = f
		} else if head, ok := strings.CutPrefix(line, "declare "); ok {
			name, f := formOf(head)
			known[name] = f
		}
	}
	in := ""
	for rest := module; rest != ""; {
		line := ""
		line, rest, _ = strings.Cut(rest, "\n")
		if head, ok := strings.CutPrefix(line, "define "); ok {
			in, _ = formOf(head)
			continue
		}
		if !strings.HasPrefix(line, "  ") {
			continue
		}
		name, call, ok := called(line)
		if !ok {
			continue
		}
		if f, ok := known[name]; ok && !f.agrees(call) {
			return "a call of " + name + " as " + call.String() + " in " + in + ", which is defined as " + f.String()
		}
	}
	return ""
}

// formOf returns the name and the form of the function whose definition or declaration goes on with
// head, after its first word.
func formOf(head string) (string, form) {
	at := nameStart(head)
	if at < 0 {
		return "", form{}
	}
	name, rest := nameAt(head[at:])
	f := form{result: lastType(head[:at])}
	f.params, f.more = typesIn(inside(rest))
	return name, f
}

// called returns the name of the function that a line calls and the form of the call, where the line
// is a call that names one.
func called(line string) (string, form, bool) {
	text := strings.TrimLeft(line, " ")
	if strings.HasPrefix(text, "%") {
		_, after, ok := strings.Cut(text, " = ")
		if !ok {
			return "", form{}, false
		}
		text = after
	}
	for _, word := range []string{"tail ", "musttail ", "notail "} {
		text = strings.TrimPrefix(text, word)
	}
	rest, ok := strings.CutPrefix(text, "call ")
	if !ok {
		if rest, ok = strings.CutPrefix(text, "invoke "); !ok {
			return "", form{}, false
		}
	}
	at := nameStart(rest)
	if at < 0 || strings.Contains(rest[:at], "asm ") {
		return "", form{}, false
	}
	before := strings.TrimRight(rest[:at], " ")
	if strings.HasSuffix(before, "(") || strings.HasSuffix(before, ",") || strings.Count(before, "(") != strings.Count(before, ")") {
		return "", form{}, false // the name is an argument of a call through a pointer
	}
	name, after := nameAt(rest[at:])
	if !strings.HasPrefix(after, "(") {
		return "", form{}, false
	}
	if strings.HasSuffix(before, ")") {
		// `i32 (ptr, ...) @printf(`: the type of the function is written out.
		before = before[:opening(before)]
	}
	f := form{result: lastType(before)}
	f.params, _ = typesIn(inside(after))
	return name, f, true
}

// nameStart returns where the first name of a global stands that is in no quotes, or -1.
func nameStart(text string) int {
	quoted := false
	for i := 0; i < len(text); i++ {
		switch text[i] {
		case '"':
			quoted = !quoted
		case '@':
			if !quoted {
				return i
			}
		}
	}
	return -1
}

// nameAt splits a text that begins with the name of a global behind that name.
func nameAt(text string) (string, string) {
	if strings.HasPrefix(text, "@\"") {
		if end := strings.IndexByte(text[2:], '"'); end >= 0 {
			return text[:end+3], text[end+3:]
		}
	}
	for i := 1; i < len(text); i++ {
		switch text[i] {
		case '(', ' ', ',', ')':
			return text[:i], text[i:]
		}
	}
	return text, ""
}

// inside returns what stands between the parenthesis that a text begins with and the one that ends it.
func inside(text string) string {
	depth, quoted := 0, false
	for i := 0; i < len(text); i++ {
		if text[i] == '"' {
			quoted = !quoted
		}
		if quoted {
			continue
		}
		switch text[i] {
		case '(', '{', '[', '<':
			depth++
		case ')', '}', ']', '>':
			depth--
			if depth == 0 {
				return text[1:i]
			}
		}
	}
	return ""
}

// opening returns where the bracket stands that the last byte of a text closes.
func opening(text string) int {
	depth := 0
	for i := len(text) - 1; i >= 0; i-- {
		switch text[i] {
		case ')', '}', ']', '>':
			depth++
		case '(', '{', '[', '<':
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return 0
}

// typesIn returns the types of a list of parameters or arguments, and whether it ends in dots.
func typesIn(list string) ([]string, bool) {
	out := []string{}
	depth, quoted, from := 0, false, 0
	for i := 0; i <= len(list); i++ {
		if i < len(list) {
			if list[i] == '"' {
				quoted = !quoted
			}
			if quoted {
				continue
			}
			switch list[i] {
			case '(', '{', '[', '<':
				depth++
			case ')', '}', ']', '>':
				depth--
			}
			if list[i] != ',' || depth > 0 {
				continue
			}
		}
		one := strings.TrimSpace(list[from:i])
		from = i + 1
		if one == "..." {
			return out, true
		}
		if one != "" {
			out = append(out, firstType(one))
		}
	}
	return out, false
}

// firstType returns the type that a parameter or an argument begins with, without its spaces.
func firstType(text string) string {
	switch text[0] {
	case '{', '[', '<':
		depth := 0
		for i := 0; i < len(text); i++ {
			switch text[i] {
			case '{', '[', '<':
				depth++
			case '}', ']', '>':
				depth--
				if depth == 0 {
					return strings.ReplaceAll(text[:i+1], " ", "")
				}
			}
		}
	}
	word, _, _ := strings.Cut(text, " ")
	return word
}

// lastType returns the type that a text ends with, without its spaces: what stands before it are the
// linkage of a definition and what is said of the result.
func lastType(text string) string {
	text = strings.TrimRight(text, " ")
	if text == "" {
		return ""
	}
	switch text[len(text)-1] {
	case '}', ']', '>':
		return strings.ReplaceAll(text[opening(text):], " ", "")
	}
	return text[strings.LastIndexByte(text, ' ')+1:]
}
