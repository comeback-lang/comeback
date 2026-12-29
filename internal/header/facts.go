// Package header makes a package of comeback out of a header of C.
//
// Nothing of C is parsed here that decides anything. cb writes a file of C that asks for the names
// that a program takes from a header (see Ask), and clang turns it into LLVM IR with what a debugger
// wants to know. That says everything about a type: the names, the sizes, the places of the fields, the
// signs of the numbers and the values of the constants, as the target has them. From it comes a file of
// comeback with the declarations (see Write), which is checked as every other file is.
package header

import (
	"strconv"
	"strings"
)

// null stands for a part of a node that is `null`, and none for one that is not there.
const (
	null = -1
	none = -2
)

// node is one node of what clang writes for a debugger: `!DIBasicType(name: "int", size: 32)`, or a
// list of others, `!{!1, null}`, whose kind is empty.
type node struct {
	kind   string
	parts  []int
	fields map[string]string // each as it is written, and a text without its quotes
}

// global is a variable of the IR: what it holds from the start, and the node that describes it.
type global struct {
	value string
	about int
}

// facts is what the IR of an asking file says.
type facts struct {
	nodes   []node // by number
	globals map[string]global
	inner   map[string]bool   // the functions and variables that this file alone has: `static inline` in the header
	apple   bool              // the target is macOS, whose linker knows each name of C with a `_` before it
	texts   map[string]string // the bytes of the constant texts, by the name of the variable
	groups  map[string]string // by function, the group of its attributes, `#0`
	never   map[string]bool   // the groups that say of a function that it never returns
}

// readFacts reads the IR of an asking file. clang writes each node, each variable and the head of each
// function on a line of its own, from the first column.
func readFacts(ir string) facts {
	f := facts{nodes: []node{}, globals: map[string]global{}, inner: map[string]bool{}, texts: map[string]string{}, groups: map[string]string{}, never: map[string]bool{}}
	for at := 0; at < len(ir); {
		end := strings.IndexByte(ir[at:], '\n')
		if end < 0 {
			end = len(ir) - at
		}
		line := ir[at : at+end]
		at += end + 1
		switch {
		case strings.HasPrefix(line, "!"):
			f.node(line)
		case strings.HasPrefix(line, "@"):
			f.global(line)
			if name, rest := nameAt(line); strings.HasPrefix(rest, " = internal ") {
				f.inner[name] = true
			}
		case strings.HasPrefix(line, "target triple = "):
			f.apple = strings.Contains(line, "-apple-")
		case strings.HasPrefix(line, "define internal "):
			if start := strings.IndexByte(line, '@'); start >= 0 {
				name, _ := nameAt(line[start:])
				f.inner[name] = true
				f.groups[name] = GroupOf(line)
			}
		case strings.HasPrefix(line, "declare "):
			if start := strings.IndexByte(line, '@'); start >= 0 {
				name, _ := nameAt(line[start:])
				f.groups[name] = GroupOf(line)
			}
		default:
			if group, never := NeverReturns(line); never {
				f.never[group] = true
			}
		}
	}
	f.join()
	return f
}

// GroupOf returns the name of the group with the attributes of a function that a line of the IR declares or defines,
// `#0`, and nothing where it has none.
func GroupOf(line string) string {
	_, behind, is := strings.Cut(line[strings.LastIndexByte(line, ')')+1:], " #")
	if !is {
		return ""
	}
	end := 0
	for end < len(behind) && behind[end] >= '0' && behind[end] <= '9' {
		end++
	}
	return "#" + behind[:end]
}

// NeverReturns reads a line of the IR that says which attributes a group has. It returns the name of one that says of
// a function that it never returns, `_Noreturn` in C.
func NeverReturns(line string) (string, bool) {
	rest, is := strings.CutPrefix(line, "attributes ")
	if !is {
		return "", false
	}
	group, words, _ := strings.Cut(rest, " = { ")
	words, _, _ = strings.Cut(words, "\"") // what stands in quotes is about the processor
	for _, word := range strings.Fields(words) {
		if word == "noreturn" {
			return group, true
		}
	}
	return "", false
}

// join makes one type of a struct, a union or an enum that a header names in several places. To C each
// `struct x` that stands in the parameters of a function first, before the header declares it, is a type of
// that function alone. The header means one type with all of them, and only that one can be named.
func (f *facts) join() {
	first, whole, several := map[string]int{}, map[string]int{}, map[string]bool{}
	key := func(n node) string {
		if n.kind != "DICompositeType" || n.fields["name"] == "" || f.inFunction(n) {
			return ""
		}
		return n.fields["tag"] + " " + n.fields["name"]
	}
	for id, n := range f.nodes {
		name := key(n)
		if name == "" {
			continue
		}
		if _, known := first[name]; !known {
			first[name] = id
		}
		if !n.has("DIFlagFwdDecl") {
			_, known := whole[name]
			several[name] = several[name] || known
			whole[name] = id
		}
	}
	other := map[int]int{}
	for id, n := range f.nodes {
		name := key(n)
		if name == "" || !n.has("DIFlagFwdDecl") {
			continue
		}
		to := first[name]
		if at, known := whole[name]; known && !several[name] {
			to = at
		}
		if to != id {
			other[id] = to
		}
	}
	if len(other) == 0 {
		return
	}
	for id, n := range f.nodes {
		for i, part := range n.parts {
			if to, is := other[part]; is {
				f.nodes[id].parts[i] = to
			}
		}
		for _, field := range []string{"baseType", "type"} {
			if to, is := other[n.ref(field)]; is {
				f.nodes[id].fields[field] = "!" + strconv.Itoa(to)
			}
		}
	}
}

// node reads `!12 = distinct !DIDerivedType(tag: DW_TAG_member, ...)` or `!12 = !{!1, null}`.
func (f *facts) node(line string) {
	left, right, is := strings.Cut(line, " = ")
	n, err := strconv.Atoi(strings.TrimPrefix(left, "!"))
	if !is || err != nil || n < 0 || n > 1<<24 {
		return
	}
	for len(f.nodes) <= n {
		f.nodes = append(f.nodes, node{kind: "?"})
	}
	right = strings.TrimPrefix(right, "distinct ")
	if list, is := strings.CutPrefix(right, "!{"); is {
		made := node{parts: []int{}}
		for _, part := range split(strings.TrimSuffix(list, "}")) {
			made.parts = append(made.parts, reference(part))
		}
		f.nodes[n] = made
		return
	}
	kind, rest, is := strings.Cut(strings.TrimPrefix(right, "!"), "(")
	if !is {
		return
	}
	made := node{kind: kind, fields: map[string]string{}}
	for _, part := range split(strings.TrimSuffix(rest, ")")) {
		key, value, is := strings.Cut(part, ": ")
		if !is {
			continue
		}
		if text, is := strings.CutPrefix(value, "\""); is {
			value = unescaped(strings.TrimSuffix(text, "\""))
		}
		made.fields[key] = value
	}
	f.nodes[n] = made
}

// reference reads `!12` or `null`.
func reference(text string) int {
	if text == "null" {
		return null
	}
	digits, is := strings.CutPrefix(text, "!")
	if n, err := strconv.Atoi(digits); is && err == nil {
		return n
	}
	return none
}

// split parts a text at the commas that stand in no brackets and in no quotes.
func split(text string) []string {
	parts := []string{}
	depth, start := 0, 0
	quoted := false
	for i := 0; i < len(text); i++ {
		switch b := text[i]; {
		case b == '"':
			quoted = !quoted
		case quoted:
		case b == '(' || b == '{' || b == '[' || b == '<':
			depth++
		case b == ')' || b == '}' || b == ']' || b == '>':
			depth--
		case b == ',' && depth == 0:
			parts = append(parts, strings.TrimSpace(text[start:i]))
			start = i + 1
		}
	}
	if last := strings.TrimSpace(text[start:]); last != "" {
		parts = append(parts, last)
	}
	return parts
}

// unescaped returns the bytes of a text of the IR, in which a byte that cannot stand there is written as
// two digits behind a backslash, `\22`, and a backslash as two of them.
func unescaped(text string) string {
	if !strings.Contains(text, "\\") {
		return text
	}
	var out strings.Builder
	for i := 0; i < len(text); i++ {
		if text[i] == '\\' && i+2 < len(text) {
			if n, err := strconv.ParseUint(text[i+1:i+3], 16, 8); err == nil {
				out.WriteByte(byte(n))
				i += 2
				continue
			}
		}
		if strings.HasPrefix(text[i:], `\\`) {
			i++
		}
		out.WriteByte(text[i])
	}
	return out.String()
}

// nameAt reads the name at the start of a text, `@name` or `@"a name"`, and returns what is behind it. A
// name that is written for the linker itself starts with the byte 1, which is kept.
func nameAt(text string) (string, string) {
	text = strings.TrimPrefix(text, "@")
	if quoted, is := strings.CutPrefix(text, "\""); is {
		name, rest, _ := strings.Cut(quoted, "\"")
		return unescaped(name), rest
	}
	end := 0
	for end < len(text) && (isWord(text[end]) || text[end] == '.' || text[end] == '$' || text[end] == '-') {
		end++
	}
	return text[:end], text[end:]
}

// global reads `@cb_f0 = dso_local global ptr @open_db, align 8, !dbg !0`.
func (f *facts) global(line string) {
	name, rest := nameAt(line)
	at := strings.Index(rest, " global ")
	length := len(" global ")
	if constant := strings.Index(rest, " constant "); at < 0 || constant >= 0 && constant < at {
		at, length = constant, len(" constant ")
	}
	if at < 0 {
		return
	}
	parts := split(rest[at+length:])
	if len(parts) == 0 {
		return
	}
	g := global{about: none}
	for _, part := range parts {
		if number, is := strings.CutPrefix(part, "!dbg "); is {
			g.about = reference(number)
		}
	}
	// The type stands before the value: `i32 65`, `ptr @open_db`, `[3 x i8] c"db\00"`.
	first := parts[0]
	depth := 0
	for i := 0; i < len(first) && g.value == ""; i++ {
		switch first[i] {
		case '[', '{', '<', '(':
			depth++
		case ']', '}', '>', ')':
			depth--
		case ' ':
			if depth == 0 {
				g.value = first[i+1:]
			}
		}
	}
	if size, is := strings.CutPrefix(first, "["); is && g.value == "zeroinitializer" {
		// A text of zeros is written so, and the empty one is that of a single one.
		if n, err := strconv.Atoi(strings.TrimSuffix(size, " x i8] "+g.value)); err == nil && n > 0 && n < 1<<16 {
			f.texts[name] = strings.Repeat("\x00", n-1)
		}
	}
	if text, is := strings.CutPrefix(g.value, "c\""); is {
		f.texts[name] = strings.TrimSuffix(unescaped(strings.TrimSuffix(text, "\"")), "\x00")
	}
	f.globals[name] = g
}

// inFunction reports whether a type is declared in the body of a function, where nothing else can name it.
func (f facts) inFunction(n node) bool {
	kind := f.at(n.ref("scope")).kind
	return strings.HasPrefix(kind, "DISub") || strings.HasPrefix(kind, "DILexical")
}

// at returns a node by its number.
func (f facts) at(id int) node {
	if id < 0 || id >= len(f.nodes) {
		return node{kind: "?"}
	}
	return f.nodes[id]
}

// has reports whether a node has a flag: `DIFlagFwdDecl`.
func (n node) has(flag string) bool {
	for _, word := range strings.Split(n.fields["flags"], " | ") {
		if word == flag {
			return true
		}
	}
	return false
}

// ref returns the node that a field names.
func (n node) ref(key string) int {
	value, is := n.fields[key]
	if !is {
		return none
	}
	return reference(value)
}

// bits returns a number of a node, 0 where it has none: a size and a place are given in bits.
func (n node) bits(key string) int64 {
	value, err := strconv.ParseInt(n.fields[key], 10, 64)
	if err != nil {
		return 0
	}
	return value
}

func isWord(b byte) bool {
	return b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9' || b == '_' || b >= 0x80
}
