package build

import "strings"

// blanked returns the text of a C file with spaces in the place of everything that is no code of its own:
// comments, texts, and the lines of the preprocessor. Every other byte stands where it stood.
func blanked(text string) string {
	out := []byte(text)
	lineStart := true
	// blank takes the bytes away from at to end, and leaves the ends of lines.
	blank := func(at int, end int) int {
		end = min(end, len(out))
		for i := at; i < end; i++ {
			if out[i] != '\n' {
				out[i] = ' '
			}
		}
		return end
	}
	for i := 0; i < len(text); {
		b := text[i]
		end := i + 1
		switch {
		case b == '\n':
			lineStart = true
			i++
			continue
		case b == ' ' || b == '\t' || b == '\r':
			i++
			continue
		case b == '#' && lineStart:
			for end < len(text) && text[end] != '\n' {
				if text[end] == '\\' {
					end++
				}
				end++
			}
			i = blank(i, end)
			continue
		case strings.HasPrefix(text[i:], "//"):
			for end < len(text) && text[end] != '\n' {
				end++
			}
			i = blank(i, end)
			continue
		case strings.HasPrefix(text[i:], "/*"):
			rest := strings.Index(text[i+2:], "*/")
			if rest < 0 {
				blank(i, len(text))
				return string(out)
			}
			i = blank(i, i+rest+4)
			continue
		case b == '"' || b == '\'':
			for end < len(text) && text[end] != b && text[end] != '\n' {
				if text[end] == '\\' {
					end++
				}
				end++
			}
			i = blank(i, end+1)
		default:
			i++
		}
		lineStart = false
	}
	return string(out)
}

// isNameByte reports whether a byte stands in a name of C, where clang takes `$` for a letter.
func isNameByte(b byte) bool { return isWordByte(b) || b == '$' }

// defines finds the definition of a name in the text of a C file, and reports whether it is `static`.
// What stands in braces defines nothing for others, and a definition that a macro writes is not found.
func defines(text string, name string) (at int, static bool, found bool) {
	code := blanked(text)
	braces, round, here := 0, 0, -1
	isStatic, isExtern, isCalled := false, false, false
	isTag := false // the next name is one of a struct, a union or an enum
	reset := func() { here, isStatic, isExtern, isCalled, isTag = -1, false, false, false, false }
	for i := 0; i < len(code); i++ {
		outside := braces == 0 && round == 0
		switch b := code[i]; {
		case isNameByte(b):
			end := i
			for end < len(code) && isNameByte(code[end]) {
				end++
			}
			if outside {
				switch word := code[i:end]; {
				case word == "static":
					isStatic = true
				case word == "extern":
					isExtern = true
				case word == "struct" || word == "union" || word == "enum":
					isTag = true
				case word == "__attribute__" || word == "_Alignas":
				case isTag:
					isTag = false
				case word == name:
					here = i
				}
			}
			i = end - 1
		case b == '(':
			isCalled = isCalled || here >= 0 && outside
			round++
		case b == ')':
			round--
		case b == '{' || b == '=':
			if outside && here >= 0 {
				return here, isStatic, true
			}
			if b == '{' {
				braces++
				isTag = false
			}
		case b == '}':
			braces--
			if braces == 0 {
				reset()
			}
		case b == ';' && outside:
			if here >= 0 && !isExtern && !isCalled {
				return here, isStatic, true
			}
			reset()
		}
	}
	return 0, false, false
}

// withBody returns the functions that a C file has a body for, where its includes are expanded.
func withBody(text string) map[string]bool {
	code := blanked(text)
	out := map[string]bool{}
	braces, round := 0, 0
	last, name := "", "" // the last word, and the first one that a list of parameters stands behind
	for i := 0; i < len(code); i++ {
		switch b := code[i]; {
		case isNameByte(b):
			end := i
			for end < len(code) && isNameByte(code[end]) {
				end++
			}
			if braces == 0 && round == 0 {
				last = code[i:end]
			}
			i = end - 1
		case b == '(':
			if braces == 0 && round == 0 && name == "" && !strings.HasPrefix(last, "__") {
				name = last
			}
			round++
		case b == ')':
			round--
		case b == '{':
			if braces == 0 && name != "" {
				out[name] = true
			}
			braces++
		case b == '}' || b == ';' && round == 0:
			if b == '}' {
				braces--
			}
			if braces == 0 {
				last, name = "", ""
			}
		}
	}
	return out
}

// calls finds the first place in the functions of a C file that names another function. A call that a
// macro writes is not found.
func calls(text string, name string) (at int, found bool) {
	code := blanked(text)
	braces := 0
	for i := 0; i < len(code); i++ {
		switch b := code[i]; {
		case isNameByte(b):
			end := i
			for end < len(code) && isNameByte(code[end]) {
				end++
			}
			if braces > 0 && code[i:end] == name {
				return i, true
			}
			i = end - 1
		case b == '{':
			braces++
		case b == '}':
			braces--
		}
	}
	return 0, false
}
