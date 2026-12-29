package build

import (
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/header"
	"github.com/comeback-lang/comeback/internal/host"
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/rtir"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/target"
	"github.com/comeback-lang/comeback/internal/toolchain"
	"github.com/comeback-lang/comeback/internal/types"
)

// cSymbol is a name that a C file, or the program itself, has for the linker.
type cSymbol struct {
	name string
	// form is what a function takes and gives back, in the types of LLVM: `(i32, ptr) -> i64`. It is
	// empty for a variable, and unknownForm for a function whose form its file does not say.
	form string
	// way has the words that say how a function is called, where that is not the way of C: `win64cc`.
	way string
	// weak says that another definition of the name goes before this one.
	weak bool
	// copied says that the file has a body to look at, and that another one defines the function: `inline` in C.
	copied bool
	// never says that the file declares a function that never returns: `_Noreturn` in C.
	never bool
}

// attributeOf returns the attribute with which C asks for a way of calling that has the words way in the IR.
func attributeOf(way string) string {
	switch way {
	case "win64cc":
		return "ms_abi"
	case "x86_64_sysvcc":
		return "sysv_abi"
	case "x86_vectorcallcc":
		return "vectorcall"
	case "x86_regcallcc":
		return "regcall"
	case "swiftcc":
		return "swiftcall"
	case "swifttailcc":
		return "swiftasynccall"
	}
	return strings.TrimSuffix(way, "cc")
}

// unknownForm stands for the form of a function that is chosen when the program starts.
const unknownForm = "?"

// cRead is what the IR of a C file says of it.
type cRead struct {
	symbols  []cSymbol       // what it defines for the whole program
	uses     []cSymbol       // what it asks of others
	assembly bool            // it holds assembly
	options  bool            // it holds an option for the linker
	words    map[string]bool // each word of its assembly
	inBuilt  map[string]bool // the instructions of the IR that it uses, `rint` for `llvm.rint.f64`
}

// readIR reads the lines of LLVM IR that say what a file defines and what it uses. clang writes each
// function and each variable on a line of its own, from the first column. system is that of the program,
// in the words of Go.
func readIR(ir string, system string) cRead {
	read := cRead{symbols: []cSymbol{}, uses: []cSymbol{}, words: map[string]bool{}, inBuilt: map[string]bool{}}
	functions, others := map[string]cSymbol{}, map[string]string{} // by name, and the second names of functions
	kinds := map[string]string{}                                   // the structs, whose lines stand before the functions
	if system == "wasi" {
		kinds[narrowPointers] = ""
	}
	groups, never := []string{}, map[string]bool{} // the attributes of each of uses, and those of what never returns
	inAssembly := false                            // behind `module asm(...)`, whose texts stand on the lines that follow
	for at := 0; at < len(ir); {
		end := strings.IndexByte(ir[at:], '\n')
		if end < 0 {
			end = len(ir) - at
		}
		line := ir[at : at+end]
		at += end + 1
		if line == "" {
			continue
		}
		if inAssembly = inAssembly && line[0] == ' '; inAssembly {
			read.learn(line, system)
			continue
		}
		switch line[0] {
		case '%':
			if name, kind, is := strings.Cut(line, " = type "); is {
				kinds[name] = kind
			}
		case 'd':
			defines, declares := strings.HasPrefix(line, "define "), strings.HasPrefix(line, "declare ")
			if !defines && !declares {
				continue
			}
			s, linkage := function(line, system, kinds)
			s.weak, s.copied = linkage.weak, defines && linkage.elsewhere
			functions[s.name] = s
			switch {
			case s.name == "":
			case strings.HasPrefix(s.name, "llvm."):
				name := strings.TrimPrefix(strings.TrimPrefix(s.name, "llvm."), "experimental.constrained.")
				name, _, _ = strings.Cut(name, ".")
				read.inBuilt[name] = true
			case declares || linkage.elsewhere:
				for len(groups) < len(read.uses) {
					groups = append(groups, "")
				}
				read.uses, groups = append(read.uses, s), append(groups, header.GroupOf(line))
			case !linkage.hidden:
				read.symbols = append(read.symbols, s)
			}
		case '@':
			name, rest := irName(line, system)
			rest = strings.TrimPrefix(strings.TrimLeft(rest, " "), "= ")
			linkage := linkageOf(rest)
			switch {
			case name == "" || strings.HasPrefix(name, "llvm."):
			case linkage.elsewhere:
				read.uses = append(read.uses, cSymbol{name: name})
			case !linkage.hidden:
				read.symbols = append(read.symbols, cSymbol{name: name, weak: linkage.weak})
				if target, chosen := secondName(rest, system); chosen {
					read.symbols[len(read.symbols)-1].form = unknownForm
				} else if target != "" {
					others[name] = target
				}
			}
		case 'a':
			if group, is := header.NeverReturns(line); is {
				never[group] = true
			}
		case 'm':
			if strings.HasPrefix(line, "module asm ") || strings.HasPrefix(line, "module asm(") {
				read.assembly = true
				inAssembly = true
				read.learn(line, system)
			}
		case ' ':
			if strings.Contains(line, " = frem ") {
				read.inBuilt["frem"] = true
			}
			if strings.Contains(line, " asm ") && callsAssembly(line) {
				read.assembly = true
				_, text, _ := strings.Cut(line, " asm ")
				read.learn(text, system)
			}
		case '!':
			read.options = read.options || strings.HasPrefix(line, "!llvm.dependent-libraries = !{!") || strings.HasPrefix(line, "!llvm.linker.options = !{!")
		}
	}
	for i, group := range groups {
		read.uses[i].never = never[group]
	}
	for i, s := range read.symbols {
		target, second := others[s.name]
		for steps := 0; second && steps < len(others); steps++ {
			next, again := others[target]
			if !again {
				break
			}
			target = next
		}
		if f, is := functions[target]; is && second {
			read.symbols[i].form, read.symbols[i].way = f.form, f.way
		}
	}
	return read
}

// learn keeps the words of the texts between quotes in a line of IR that holds assembly. On macOS the name
// `f` of C is the word `_f` there.
func (read *cRead) learn(line string, system string) {
	for {
		_, rest, quoted := strings.Cut(line, "\"")
		if !quoted {
			return
		}
		text, behind, _ := strings.Cut(rest, "\"")
		line = behind
		text = unescaped(text)
		start := 0
		for i := 0; i <= len(text); i++ {
			if i < len(text) && (isWordByte(text[i]) || text[i] == '.' || text[i] == '$') {
				continue
			}
			word := text[start:i]
			start = i + 1
			for _, part := range joined([]string{word}, strings.FieldsFunc(word, func(r rune) bool { return r == '.' || r == '$' })) {
				read.words[part] = true
				if system == "darwin" {
					read.words[strings.TrimPrefix(part, "_")] = true
				}
			}
		}
	}
}

// secondName returns the name that a line gives another name to, and reports whether the program chooses
// the function as it starts: `alias i32 (i32), ptr @f`, `ifunc i32 (i32), ptr @choose`.
func secondName(rest string, system string) (string, bool) {
	for rest != "" {
		word, behind, _ := strings.Cut(rest, " ")
		switch word {
		case "ifunc":
			return "", true
		case "alias":
			at := strings.LastIndexByte(behind, '@')
			name, _ := irName(behind[max(at, 0):], system)
			return name, false
		case "global", "constant":
			return "", false
		}
		rest = behind
	}
	return "", false
}

// callsAssembly reports whether a line of IR calls a piece of assembly, and does not only have the word
// in a name or in a text.
func callsAssembly(line string) bool {
	before, _, _ := strings.Cut(line, " asm ")
	return strings.Count(before, "\"")%2 == 0 && (strings.Contains(before, "call ") || strings.Contains(before, "callbr ") || strings.Contains(before, "invoke "))
}

// onlyRead returns the IR of a C file that cb wrote without what no object is to have twice, or at all. The functions
// that show how a struct is passed are only looked at (see throughC). And with reads, cb needs nothing of the headers but
// their types: what they define is left out, with what they start before `main` and all that they ask for by it. The name
// of a function that cb calls for the linker is written there with labelled in front of it, which is taken away.
func onlyRead(ir string, system string, reads bool) string {
	kept, declared := []string{}, map[int]string{} // the lines, and the names that some of them declare
	var bodies strings.Builder                     // of the functions that stay, where a name is looked for in them
	inside, leaves := false, false                 // of a function, and of one that is left out
	inAssembly := false
	for rest := ir; rest != ""; {
		line, behind, _ := strings.Cut(rest, "\n")
		rest = behind
		if inside {
			inside = line != "}"
			if !leaves {
				kept = append(kept, line)
			}
			if !leaves && reads {
				bodies.WriteString(line + "\n")
			}
			continue
		}
		if inAssembly = inAssembly && strings.HasPrefix(line, " "); inAssembly {
			continue
		}
		words, defines := strings.CutPrefix(line, "define ")
		at := line[max(strings.IndexByte(line, '@'), 0):]
		name, behindName := irName(at, system)
		switch {
		case defines:
			inside, leaves = true, reads && !isOfCb(name) && !strings.HasPrefix(name, formOf) && !strings.HasPrefix(name, labelled)
			if leaves {
				continue
			}
			if strings.HasPrefix(name, formOf) {
				for _, word := range []string{"dso_local ", "hidden ", "protected "} {
					// These are about a name that this file defines: with them the linker looks for it here.
					words = strings.TrimPrefix(words, word)
				}
				line = "define available_externally " + words
			}
		case !reads:
		case strings.HasPrefix(line, "module asm"):
			inAssembly = true
			continue
		case strings.HasPrefix(line, "@") || strings.HasPrefix(line, "$"):
			continue // a variable, another name for something, or what it belongs together with
		case strings.HasPrefix(line, "!llvm.dependent-libraries = ") || strings.HasPrefix(line, "!llvm.linker.options = "):
			continue
		case strings.HasPrefix(line, "declare "):
			declared[len(kept)] = strings.TrimSuffix(at, behindName)
		}
		kept = append(kept, line)
	}
	var b strings.Builder
	for i, line := range kept {
		if name, is := declared[i]; !is || mentions(bodies.String(), name) {
			b.WriteString(line + "\n")
		}
	}
	return strings.ReplaceAll(strings.ReplaceAll(b.String(), "@\""+labelled, "@\""), "@\"\\01"+labelled, "@\"\\01")
}

// mentions reports whether a text of the IR has a name of it, `@f`, and not only one that starts with that.
func mentions(text string, name string) bool {
	for rest := text; ; {
		_, behind, is := strings.Cut(rest, name)
		if !is {
			return false
		}
		if strings.HasSuffix(name, "\"") || behind == "" || !isWordByte(behind[0]) && strings.IndexByte(".$-", behind[0]) < 0 {
			return true
		}
		rest = behind
	}
}

// linkage says how far a name of the IR reaches.
type linkage struct {
	hidden    bool // no other file has it
	elsewhere bool // another file defines it, also where this one has a copy to look at
	weak      bool // another file may define it as well, and goes before this one
}

// linkageOf reads the words that stand before a function or behind the name of a variable.
func linkageOf(words string) linkage {
	word, _, _ := strings.Cut(words, " ")
	switch word {
	case "internal", "private":
		return linkage{hidden: true}
	case "external", "extern_weak", "available_externally":
		return linkage{elsewhere: true}
	case "weak", "weak_odr", "linkonce", "linkonce_odr", "common":
		return linkage{weak: true}
	}
	return linkage{}
}

// irName reads the name at the start of a text, `@name` or `@"a name"`, and returns it as C has it, with
// the text behind it.
func irName(text string, system string) (string, string) {
	if !strings.HasPrefix(text, "@") {
		return "", text
	}
	text = text[1:]
	for _, main := range []string{"__main_void", "__main_argc_argv"} {
		// clang has a name for each form of `main` in a module of WebAssembly.
		if rest, is := strings.CutPrefix(text, main); is && system == "wasi" && (rest == "" || !isWordByte(rest[0])) {
			return "main", rest
		}
	}
	if quoted, is := strings.CutPrefix(text, "\""); is {
		end := strings.IndexByte(quoted, '"')
		if end < 0 {
			return "", text
		}
		return nameInC(quoted[:end], system), quoted[end+1:]
	}
	end := 0
	for end < len(text) && (isWordByte(text[end]) || text[end] == '.' || text[end] == '$' || text[end] == '-') {
		end++
	}
	return text[:end], text[end:]
}

// unescaped returns a text that stands in quotes in the IR, where a byte that is no letter of ASCII is
// written as `\C3`.
func unescaped(quoted string) string {
	var text strings.Builder
	for i := 0; i < len(quoted); i++ {
		if quoted[i] == '\\' && i+1 < len(quoted) && quoted[i+1] == '\\' {
			i++ // the sign itself, as LLVM writes it
		} else if quoted[i] == '\\' && i+2 < len(quoted) {
			if n, err := strconv.ParseUint(quoted[i+1:i+3], 16, 8); err == nil {
				text.WriteByte(byte(n))
				i += 2
				continue
			}
		}
		text.WriteByte(quoted[i])
	}
	return text.String()
}

// nameInC returns the name that the linker knows, as C has it, of one that stands in quotes in the IR. A
// name that is written for the linker itself starts with the byte 1, and on macOS a `_` stands before every
// name of C then. And what stands behind an
// `@` is the version of a name on Linux: `calloc@@V2` is a `calloc` for whoever asks for that.
func nameInC(quoted string, system string) string {
	own := unescaped(quoted)
	if given, is := strings.CutPrefix(own, "\x01"); is {
		own = given
		if system == "darwin" {
			own = strings.TrimPrefix(own, "_")
		}
	}
	// In an object file a name ends with a zero byte, also where the IR goes on behind it.
	own, _, _ = strings.Cut(own, "\x00")
	if at := strings.IndexByte(own, '@'); at > 0 {
		own = own[:at]
	}
	return own
}

// function reads a line that defines or declares a function. kinds has the structs that the file names.
func function(line string, system string, kinds map[string]string) (cSymbol, linkage) {
	at := strings.IndexByte(line, '@')
	if at < 0 {
		return cSymbol{}, linkage{}
	}
	_, before, _ := strings.Cut(line[:at], " ")
	name, rest := irName(line[at:], system)
	if !strings.HasPrefix(rest, "(") {
		return cSymbol{}, linkage{}
	}
	takes := []string{}
	ways := []string{}
	last := ""
	for _, word := range wordsOf(before) {
		switch {
		case last == "cc":
			ways = append(ways, "cc "+word)
		case word == "cc":
		case word != "ccc" && isWordByte(word[0]) && (strings.HasSuffix(word, "cc") || strings.HasSuffix(word, "_pcs")):
			ways = append(ways, word)
		}
		last = word
	}
	for _, part := range parted(rest[1:]) {
		takes = append(takes, irType(part, kinds))
		for _, word := range wordsOf(part) {
			switch word {
			case "swiftself", "swifterror", "swiftasync", "inreg", "nest", "preallocated":
				ways = append(ways, word)
			}
		}
	}
	gives := irType(before, kinds)
	form := "(" + strings.Join(takes, ", ") + ")"
	if gives != "void" {
		form += " -> " + gives
	}
	return cSymbol{name: name, form: form, way: strings.Join(ways, ", ")}, linkageOf(before)
}

// parted returns the parts of a list up to the bracket that ends it, which commas separate.
func parted(text string) []string {
	parts := []string{}
	depth, start := 0, 0
	inText := false
	for i := 0; i < len(text); i++ {
		switch b := text[i]; {
		case b == '"':
			inText = !inText
		case inText:
		case b == ')' && depth == 0:
			if last := strings.TrimSpace(text[start:i]); last != "" {
				parts = append(parts, last)
			}
			return parts
		case b == '(' || b == '{' || b == '[' || b == '<':
			depth++
		case b == ')' || b == '}' || b == ']' || b == '>':
			depth--
		case b == ',' && depth == 0:
			parts = append(parts, strings.TrimSpace(text[start:i]))
			start = i + 1
		}
	}
	return parts
}

// irType returns the type in a parameter or in front of a function, without the words that only say more
// about it. How a small integer is widened, and that a struct is copied to the stack, belongs to the way
// in which a function is called, so these words are kept. A struct has another name in every file: what counts is what
// it holds where it goes over in registers, and its size and what each byte belongs to where it lies in memory.
func irType(text string, kinds map[string]string) string {
	kind, extra := "", ""
	words := wordsOf(text)
	place := "" // of how many bytes the place of a struct in memory is a multiple
	for i, word := range words {
		if word == "align" && i+1 < len(words) {
			place = " align " + words[i+1]
		}
	}
	for _, part := range words {
		switch {
		case strings.HasPrefix(part, "byval(") || strings.HasPrefix(part, "sret("):
			word, in, _ := strings.Cut(strings.TrimSuffix(part, ")"), "(")
			size, _ := irSize(in, kinds)
			extra += " " + word + "(" + strconv.FormatInt(size, 10) + place + ":" + irBytes(in, kinds) + ")"
		case part == "signext" || part == "zeroext":
			extra += " " + part
		case kind == "" && startsType(part):
			kind = part
		}
	}
	if kind == "i1" {
		// A _Bool, which goes over as a byte does.
		kind = "i8"
	}
	if held := irParts(kind, kinds); len(held) > 1 {
		kind = "{" + strings.Join(held, ", ") + "}"
	} else if len(held) == 1 {
		kind = held[0]
	}
	return kind + extra
}

// irBytes says of each byte of a type of the IR what it belongs to: `p` for a pointer, `f` and `d` for the two numbers
// with a fraction, `i` for a whole number of more than one byte, `_` for room between two fields, and `?` where the IR does
// not say. Such a byte may be a small number or a part of a text, and one of a union belongs to several fields.
func irBytes(kind string, kinds map[string]string) string {
	const most = 1 << 16
	size, _ := irSize(kind, kinds)
	if size > most {
		return ""
	}
	of, is := kinds[kind]
	if is && !strings.HasPrefix(kind, "%union.") && !strings.HasPrefix(kind, "%\"union.") {
		return irBytes(of, kinds)
	}
	text := ""
	if inner, packed := inBrackets(kind, "<{", "}>"); packed {
		for _, part := range parted(inner + ")") {
			text += irBytes(part, kinds)
		}
	} else if inner, is := inBrackets(kind, "{", "}"); is {
		for _, part := range parted(inner + ")") {
			_, at := irSize(part, kinds)
			for at > 0 && int64(len(text))%at != 0 {
				text += "_"
			}
			text += irBytes(part, kinds)
		}
		for int64(len(text)) < size {
			text += "_"
		}
	} else if inner, is := inBrackets(kind, "[", "]"); is {
		count, of, _ := strings.Cut(inner, " x ")
		number, _ := strconv.Atoi(count)
		text = strings.Repeat(irBytes(of, kinds), number)
	} else if letter, known := map[string]string{"ptr": "p", "float": "f", "double": "d", "i16": "i", "i32": "i", "i64": "i"}[kind]; known {
		text = strings.Repeat(letter, int(size))
	}
	for int64(len(text)) < size {
		text += "?"
	}
	return text
}

// withoutPlaces returns a form without what it says of the places of structs in memory.
func withoutPlaces(form string) string {
	for {
		before, behind, is := strings.Cut(form, " align ")
		if !is {
			return form
		}
		form = before + strings.TrimLeft(behind, "0123456789")
	}
}

// placeInC returns the first number in the form of a function of C that says of what the address of a struct is a multiple,
// where the program has another one there, and whether that struct is the result.
func placeInC(one string, other string) (int64, bool) {
	places, others := strings.Split(one, " align "), strings.Split(other, " align ")
	for i := 1; i < len(places) && i < len(others); i++ {
		digits, _, _ := strings.Cut(places[i], ":")
		if number, _, _ := strings.Cut(others[i], ":"); number != digits {
			place, _ := strconv.ParseInt(digits, 10, 64)
			before := places[i-1]
			return place, strings.Contains(before[max(strings.LastIndexByte(before, ' '), 0):], "sret(")
		}
	}
	return 0, false
}

// sameForm reports whether a function takes and returns what the program calls it with, as far as the IR says it. Where a
// struct lies in memory, a byte that is known on both sides belongs to the same in both. And where C has a field, the
// program has more than room. The other way round it may be a field of a few bits, for which the program has a number.
func sameForm(one string, other string) bool {
	for {
		before, behind, is := strings.Cut(one, ":")
		otherBefore, otherBehind, too := strings.Cut(other, ":")
		if before != otherBefore || is != too {
			return false
		}
		if !is {
			return true
		}
		bytes, rest, _ := strings.Cut(behind, ")")
		otherBytes, otherRest, _ := strings.Cut(otherBehind, ")")
		for i := 0; i < len(bytes) && i < len(otherBytes); i++ {
			if bytes[i] != otherBytes[i] && bytes[i] != '?' && bytes[i] != '_' && otherBytes[i] != '?' {
				return false
			}
		}
		one, other = rest, otherRest
	}
}

// irParts returns the numbers and the pointers that a type of the IR holds, in their order.
func irParts(kind string, kinds map[string]string) []string {
	const most = 64
	if of, is := kinds[kind]; is {
		return irParts(of, kinds)
	}
	if inner, is := inBrackets(kind, "{", "}"); is {
		parts := []string{}
		for _, part := range parted(inner + ")") {
			parts = append(parts, irParts(part, kinds)...)
		}
		return parts
	}
	if inner, is := inBrackets(kind, "[", "]"); is {
		count, of, _ := strings.Cut(inner, " x ")
		number, err := strconv.Atoi(count)
		held := irParts(of, kinds)
		if err != nil || number*len(held) > most {
			return []string{kind}
		}
		parts := []string{}
		for range number {
			parts = append(parts, held...)
		}
		return parts
	}
	return []string{kind}
}

// inBrackets returns what stands between two brackets, which are the first and the last sign of a text.
func inBrackets(text string, open string, closed string) (string, bool) {
	inner, is := strings.CutPrefix(text, open)
	if !is || !strings.HasSuffix(inner, closed) {
		return "", false
	}
	return strings.TrimSuffix(inner, closed), true
}

// narrowPointers stands among the types of a file for a target whose pointers have 32 bits.
const narrowPointers = "ptr of 32 bits"

// irSize returns the size of a type of the IR in bytes, and of how many its place is a multiple. Both are 0 for one
// that cb does not know, or whose file says nothing of it.
func irSize(kind string, kinds map[string]string) (int64, int64) {
	if of, is := kinds[kind]; is {
		return irSize(of, kinds)
	}
	if inner, is := inBrackets(kind, "<{", "}>"); is {
		size := int64(0)
		for _, part := range parted(inner + ")") {
			own, _ := irSize(part, kinds)
			size += own
		}
		return size, 1
	}
	if inner, is := inBrackets(kind, "{", "}"); is {
		size, align := int64(0), int64(1)
		for _, part := range parted(inner + ")") {
			own, at := irSize(part, kinds)
			at = max(at, 1)
			size = (size+at-1)/at*at + own
			align = max(align, at)
		}
		return (size + align - 1) / align * align, align
	}
	for _, brackets := range [][2]string{{"[", "]"}, {"<", ">"}} {
		if inner, is := inBrackets(kind, brackets[0], brackets[1]); is {
			count, of, _ := strings.Cut(inner, " x ")
			number, _ := strconv.ParseInt(count, 10, 64)
			size, align := irSize(of, kinds)
			if brackets[0] == "<" {
				align = size * number
			}
			return size * number, align
		}
	}
	switch kind {
	case "half", "bfloat":
		return 2, 2
	case "float":
		return 4, 4
	case "ptr":
		if _, narrow := kinds[narrowPointers]; narrow {
			return 4, 4
		}
		return 8, 8
	case "double":
		return 8, 8
	case "x86_fp80", "fp128":
		return 16, 16
	}
	if bits, err := strconv.ParseInt(strings.TrimPrefix(kind, "i"), 10, 64); err == nil {
		return (bits + 7) / 8, (bits + 7) / 8
	}
	return 0, 0
}

// wordsOf returns the words of a text, where what stands in brackets belongs to the word before it.
func wordsOf(text string) []string {
	words := []string{}
	depth, start := 0, -1
	for i := 0; i <= len(text); i++ {
		if i == len(text) || text[i] == ' ' && depth == 0 {
			if start >= 0 {
				words = append(words, text[start:i])
			}
			start = -1
			continue
		}
		if start < 0 {
			start = i
		}
		switch text[i] {
		case '(', '{', '[', '<':
			depth++
		case ')', '}', ']', '>':
			depth--
		}
	}
	return words
}

// startsType reports whether a word of the IR is a type: a number, a pointer, a struct, an array or a
// vector, or the dots of a function that takes any arguments.
func startsType(word string) bool {
	switch word {
	case "void", "ptr", "float", "double", "half", "bfloat", "fp128", "x86_fp80", "...":
		return true
	}
	if digits, is := strings.CutPrefix(word, "i"); is && digits != "" && strings.Trim(digits, "0123456789") == "" {
		return true
	}
	return strings.HasPrefix(word, "%") || strings.HasPrefix(word, "{") || strings.HasPrefix(word, "[") || strings.HasPrefix(word, "<")
}

// renamed returns IR with another name for the file that it was made of.
func renamed(ir string, name string) string {
	const mark = "\nsource_filename = "
	at := strings.Index(ir, mark)
	if at < 0 {
		return ir
	}
	at += len(mark)
	end := strings.IndexByte(ir[at:], '\n')
	if end < 0 {
		return ir
	}
	quoted := ""
	for i := 0; i < len(name); i++ {
		if b := name[i]; b < ' ' || b > '~' || b == '"' || b == '\\' {
			quoted += "\\" + strings.ToUpper(strconv.FormatUint(uint64(b)+0x100, 16)[1:])
		} else {
			quoted += name[i : i+1]
		}
	}
	return ir[:at] + "\"" + quoted + "\"" + ir[at+end:]
}

// listed writes the names that a C file defines, those that it takes from the system, those that clang
// has it call, and how it calls the functions of others, as a text that is kept with its object, and unlisted reads it.
func listed(symbols []cSymbol, taken []string, written []string, calls []cSymbol) string {
	var b strings.Builder
	for _, s := range symbols {
		weak := ""
		if s.weak {
			weak = "weak"
		}
		b.WriteString(s.name + "\t" + s.form + "\t" + s.way + "\t" + weak + "\n")
	}
	for _, name := range taken {
		b.WriteString(name + "\n")
	}
	for _, name := range written {
		b.WriteString(name + "\tclang\n")
	}
	for _, s := range calls {
		copied, never := "", ""
		if s.copied {
			copied = "inline"
		}
		if s.never {
			never = "never returns"
		}
		b.WriteString(s.name + "\t" + s.form + "\t" + s.way + "\t" + copied + "\t" + never + "\n")
	}
	return b.String()
}

func unlisted(text string) ([]cSymbol, []string, []string, []cSymbol) {
	symbols, taken, written, calls := []cSymbol{}, []string{}, []string{}, []cSymbol{}
	for _, line := range strings.Split(text, "\n") {
		parts := strings.Split(line, "\t")
		switch {
		case len(parts) == 4:
			symbols = append(symbols, cSymbol{name: parts[0], form: parts[1], way: parts[2], weak: parts[3] != ""})
		case len(parts) == 5:
			calls = append(calls, cSymbol{name: parts[0], form: parts[1], way: parts[2], copied: parts[3] != "", never: parts[4] != ""})
		case len(parts) == 2:
			written = append(written, parts[0])
		case line != "":
			taken = append(taken, line)
		}
	}
	return symbols, taken, written, calls
}

// asked parts the names that an object asks for where the IR it was made of has none of them. The first
// are those of assembly, which stand among its words. The others are functions of the system that clang
// calls by itself: `rint` is an instruction of the IR, and a call where the processor has none for it, also
// where assembly has the word as well. `puts` comes for a `printf`, and `wcslen` for a loop.
func (read cRead) asked(object names) ([]cSymbol, []string) {
	known := map[string]bool{}
	for _, s := range read.uses {
		known[s.name] = true
	}
	byAssembly, byClang := []cSymbol{}, []string{}
	for _, name := range object.may {
		// `.weak f` in assembly asks for it as well. clang does so for nothing that is of the system.
		if read.words[name] && !known[name] {
			known[name] = true
			byAssembly = append(byAssembly, cSymbol{name: name, form: unknownForm})
		}
	}
	for _, name := range object.asks {
		if known[name] {
			continue
		}
		known[name] = true
		if read.words[name] && !read.isBuiltIn(name) {
			byAssembly = append(byAssembly, cSymbol{name: name, form: unknownForm})
		} else {
			byClang = append(byClang, name)
		}
	}
	return byAssembly, byClang
}

// called has the instructions of the IR for which the processor may have none, so that each is a call of the
// function of C that has its name. `prefetch` and the many others are never a call.
const called = " acos asin atan atan2 ceil copysign cos cosh exp exp10 exp2 floor fma frexp ldexp llrint llround log log10 log2 lrint lround memcpy memmove memset modf nearbyint pow rint round roundeven sin sincos sinh sqrt tan tanh trunc "

// isBuiltIn reports whether a function of C may come from an instruction of the IR that the file uses. One
// for a `float` ends in `f`, one for a `long double` in `l`, and one for a `__float128` in `f128`.
func (read cRead) isBuiltIn(name string) bool {
	for _, end := range []string{"", "f", "l", "f128"} {
		of, has := strings.CutSuffix(name, end)
		if !has {
			continue
		}
		from := []string{}
		switch of {
		case "fmin":
			from = append(from, "minnum")
		case "fmax":
			from = append(from, "maxnum")
		case "fminimum":
			from = append(from, "minimum")
		case "fmaximum":
			from = append(from, "maximum")
		case "fmod":
			from = append(from, "frem")
		case "sincos":
			// It is one call for the two of a value.
			from = append(from, "sin", "cos", "sincos")
		default:
			if strings.Contains(called, " "+of+" ") {
				from = append(from, of)
			}
		}
		for _, instruction := range from {
			if read.inBuilt[instruction] {
				return true
			}
		}
	}
	return false
}

// joinedSymbols returns what a C file defines for the whole program, with the names that its assembly
// defines, which only the object has. It has those of a sanitizer as well, one in each file, which the
// linker makes one of.
func joinedSymbols(read cRead, object names) []cSymbol {
	symbols := []cSymbol{}
	symbols = append(symbols, read.symbols...)
	if !read.assembly {
		return symbols
	}
	known := map[string]bool{}
	for _, s := range read.symbols {
		known[s.name] = true
	}
	for _, d := range object.defines {
		if !known[d.name] && !strings.HasPrefix(d.name, "___asan_") && !strings.HasPrefix(d.name, "__odr_asan_") {
			known[d.name] = true
			symbols = append(symbols, cSymbol{name: d.name, form: unknownForm, weak: d.weak})
		}
	}
	return symbols
}

// takenFrom returns the names among those that a C file uses which a header outside of the program
// declares. text is the file with its includes expanded, where a line such as `# 12
// "/usr/include/stdlib.h" 1 3 4` says from which file the next one is. The 3 there says that clang takes
// it for one of the system, as a pragma has it do with any file, so the path is what counts. from has the
// files that clang read: a `#line` can write any other name, and what follows it still belongs to the
// file that it stands in. What assembly uses may be a function or a variable.
func takenFrom(program mir.Program, text string, from []string, uses []cSymbol) []string {
	asked, functions, either := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, s := range uses {
		asked[s.name] = true
		functions[s.name] = s.form != ""
		either[s.name] = s.form == unknownForm
	}
	wasRead := map[string]bool{}
	for _, path := range from {
		wasRead[path] = true
	}
	taken := []string{}
	system, outside := false, map[string]bool{}
	open := brackets{}
	for at := 0; at < len(text); {
		end := strings.IndexByte(text[at:], '\n')
		if end < 0 {
			end = len(text) - at
		}
		line := text[at : at+end]
		at += end + 1
		if path, is := markedFile(line); is {
			if wasRead[path] {
				_, known := outside[path]
				if !known {
					outside[path] = filepath.IsAbs(path) && !inTree(program, path)
				}
				if !system {
					open = brackets{}
				}
				system = outside[path]
			}
			continue
		}
		if !system {
			continue
		}
		for i := 0; i < len(line); i++ {
			switch b := line[i]; {
			case b == '"' || b == '\'':
				length := closing(line[i+1:], b)
				// Either may have another name for the linker: `extern int sscanf (...) __asm__ (""
				// "__isoc99_sscanf")`.
				if name := line[i+1 : i+1+length]; asked[name] {
					taken = append(taken, name)
					asked[name] = false
				}
				i += length + 1
			case isWordByte(b):
				start := i
				for i+1 < len(line) && isWordByte(line[i+1]) {
					i++
				}
				name := line[start : i+1]
				call := calledAt(line, start, text[at-end-1+i+1:])
				if asked[name] && (functions[name] == call || either[name]) && open.declares(call) {
					taken = append(taken, name)
					asked[name] = false
				}
				open.before = name
			default:
				open.take(b, line[i+1:])
			}
		}
	}
	return taken
}

// calledAt reports whether the bracket of the parameters stands behind a name that starts at a place of a
// line: `int name(int)`, and `int (name)(int)`, which keeps a macro of that name away. behind is the text
// that follows the name, on this line and the next ones.
func calledAt(line string, start int, behind string) bool {
	behind = pastSpace(behind)
	before := strings.TrimRight(line[:start], " \t")
	for strings.HasSuffix(before, "(") {
		rest, closed := strings.CutPrefix(behind, ")")
		if !closed {
			break
		}
		behind = pastSpace(rest)
		before = strings.TrimRight(before[:len(before)-1], " \t")
	}
	return strings.HasPrefix(behind, "(")
}

// pastSpace returns a text of C from its next sign on. A comment over many lines is a space, and clang
// writes behind it which line of the file comes next.
func pastSpace(text string) string {
	for {
		text = strings.TrimLeft(text, " \t\n")
		if !strings.HasPrefix(text, "# ") {
			return text
		}
		line, rest, _ := strings.Cut(text, "\n")
		if _, is := markedFile(line); !is {
			return text
		}
		text = rest
	}
}

// brackets says in which brackets a place of a C header stands, so that the declaration of a function or
// a variable is told from a field, a parameter, a tag, or a call in the body of a function.
type brackets struct {
	curly  int
	lists  []bool // for each round bracket, whether parameters stand in it: `int (*hook)(int)` has one that only groups
	before string // the last word
}

// take goes on over a byte that belongs to no word.
func (b *brackets) take(sign byte, behind string) {
	switch sign {
	case '{':
		b.curly++
	case '}':
		b.curly = max(b.curly-1, 0)
	case '(':
		behind = strings.TrimLeft(behind, " ")
		b.lists = append(b.lists, !strings.HasPrefix(behind, "*") && !strings.HasPrefix(behind, "^"))
	case ')':
		kept := []bool{}
		for i := 0; i+1 < len(b.lists); i++ {
			kept = append(kept, b.lists[i])
		}
		b.lists = kept
	case ';':
		b.lists = []bool{}
	}
}

// declares reports whether a name that stands here is declared for the whole program. call says that a
// bracket stands behind it, as behind that of a function.
func (b *brackets) declares(call bool) bool {
	if b.curly > 0 {
		return false
	}
	if call {
		return true
	}
	for _, list := range b.lists {
		if list {
			return false
		}
	}
	return b.before != "struct" && b.before != "union" && b.before != "enum"
}

// closing returns how many bytes stand before the quote that ends a text of C.
func closing(text string, quote byte) int {
	for i := 0; i < len(text); i++ {
		switch text[i] {
		case '\\':
			i++
		case quote:
			return i
		}
	}
	return len(text)
}

// disagreements reports where the C files of a program and the rest of it do not fit together. A name
// that a package declares with `extern` and that its C file defines has to take and return the same in
// both. And a name that a C file defines may be defined nowhere else: in another C file, in the program that
// cb makes, or in the C library, where the program calls the function of that name. A linker says nothing
// of the last. It gives every caller the one of the C file, and a file that defines `write` then changes
// what every program prints that imports its package. ir is the IR of the program, object is what clang
// made of it, and library has the names that the C library of a static program needs for itself (see
// reserved). The file returned has the C files that are shown.
func disagreements(program mir.Program, file source.File, ir string, object names, made []cObject, on target.Target, library map[string]reached) (source.File, []diag.Diagnostic) {
	diags := []diag.Diagnostic{}
	given := map[string]int32{} // the functions of the program that have a name for C, by that name
	for _, at := range namedForC(program) {
		given[program.Funcs[at].Symbol] = at
	}
	if len(made) == 0 && len(given) == 0 {
		return file, diags
	}
	files := pages{file: file}
	if diags = files.otherForms(program, made); len(diags) > 0 {
		return files.file, diags
	}
	own := readIR(ir, on.System)
	if diags = files.givenNames(program, own, given, made, on, library); len(diags) > 0 {
		return files.file, diags
	}
	defined, used, calls := map[string]bool{}, map[string]bool{}, map[string]cSymbol{}
	for _, s := range own.symbols {
		defined[s.name] = true
	}
	for _, s := range own.uses {
		used[s.name] = true
		calls[s.name] = s
	}
	// Where cb writes a function of C around another one, that is what the program calls.
	around := map[string]bool{}
	for _, f := range program.Funcs {
		if program.OnlyInC(f) {
			around[f.Extern] = true
		}
	}
	for _, object := range made {
		for _, s := range object.calls {
			if around[s.name] && object.file.Text != "" {
				used[s.name] = true
				calls[s.name] = s
			}
		}
		for _, s := range object.symbols {
			if isAround(object.file, s.name) || standsFor(object.file, s.name, on) {
				defined[s.name] = true
			}
		}
	}
	for _, name := range object.asks {
		used[name] = true
	}
	always := map[string]bool{}
	for _, name := range rtir.InAnyProgram(on) {
		used[name], always[name] = true, true
	}
	first, strong := map[string]int{}, map[string]int{}
	for i, object := range made {
		for _, s := range object.symbols {
			if !s.weak && !isAround(object.file, s.name) && !standsFor(object.file, s.name, on) {
				strong[s.name] = i
			}
		}
	}
	const most = 10
	for i, object := range made {
		for _, s := range object.symbols {
			if len(diags) == most {
				return files.file, diags
			}
			if standsFor(object.file, s.name, on) {
				continue
			}
			if isAround(object.file, s.name) {
				if called, is := calls[s.name]; is && !sameForm(s.form, called.form) {
					// What is written there means something else than cb thinks.
					return files.file, mistake([]string{"`" + s.name + "` takes and returns `" + spoken(s.form) + "` in C, and is called as `" + spoken(called.form) + "`"})
				}
				continue
			}
			if other, has := strong[s.name]; has && s.weak && made[other].file.Pkg == object.file.Pkg {
				// It stands in for the other one, where a program has none.
				continue
			}
			d := diag.Diagnostic{
				Code:    diag.CSymbolTwice,
				Primary: diag.Label{Text: "this one is the function of the whole program"},
				Related: []diag.Label{},
				Help:    []string{"where only this file uses it, make it `static`; otherwise give it a name of its own, such as `" + prefixed(program, object.file, s.name) + "`"},
			}
			if s.form == "" {
				d.Primary.Text = "this one is the variable of the whole program"
			}
			other, twice := first[s.name]
			if twice && other == i {
				// Two versions of one name.
				continue
			}
			if twice {
				d.Message = "`" + s.name + "` is defined in two C files, `" + made[other].file.Shown + "` and `" + object.file.Shown + "`"
				d.Primary.Text = "defined here"
				d.Notes = []string{"what a C file defines without `static` has one name for the whole program, and one meaning: of two the linker refuses the second, or takes one and leaves the other out without a word"}
				if of, file := made[other].file, object.file; of.Text != "" || file.Text != "" {
					// One of the two is the file that cb writes for the functions of a header that have their bodies there.
					if file.Text != "" {
						of, file = file, of
					}
					d.Message = "`" + s.name + "` is defined in the header `" + of.Shown + "`, which `" + file.Shown + "` includes too"
					if file.Text != "" {
						d.Message = "`" + s.name + "` is defined in a header that `" + of.Shown + "` and `" + file.Shown + "` both include"
					}
					d.Notes = append(d.Notes, "cb includes a header in a C file of its own, where the program calls a function that has its body in the header")
					d.Help = []string{"only declare it in the header, with `extern`, and define it in one C file"}
				}
				span, found := files.definition(made[other].file, s.name)
				if found {
					d.Related = append(d.Related, diag.Label{Span: span, Text: "and here"})
				}
				d = files.located(object.file, s.name, d)
				if d.Unlocated && !found && made[other].file.Text == "" && object.file.Text == "" {
					d.Help = []string{"neither of the two files has the name in its own text. Where it stands in a file that both include, such as a header, only declare it there, with `extern`, and define it in one C file; where a macro makes the name, give each file one of its own"}
				}
				if d.Unlocated && len(d.Related) > 0 {
					// The one of them comes from a file that the other one includes.
					d.Unlocated = false
					d.Primary.Span = d.Related[0].Span
					d.Related = []diag.Label{}
				}
				diags = append(diags, d)
				continue
			}
			first[s.name] = i
			if defined[s.name] {
				d.Message = "`" + s.name + "` is a function that cb makes, and the C file `" + object.file.Shown + "` defines it as well"
				d.Primary.Text = "defined here"
				if s.name == "main" {
					d.Message = "the C file `" + object.file.Shown + "` defines `main`, which a program has already"
					d.Notes = []string{"a program starts in the function `main` of its package main, and cb writes the `main` of C that calls it"}
					d.Help = []string{"take it out, or give it another name; where the file is a program of its own, put it into another directory"}
				}
				if at, is := given[s.name]; is {
					f := program.Funcs[at]
					d.Message = "`" + s.name + "` is defined twice, by the program and in the C file `" + object.file.Shown + "`"
					d.Related = append(d.Related, diag.Label{Span: files.heading(f), Text: "and this function has the name for C"})
					d.Notes = []string{"a symbol is one function for the linker, whatever the language it is written in"}
					d.Help = []string{"take one of the two out, or give it another name"}
				}
				d = files.located(object.file, s.name, d)
				if d.Unlocated && len(d.Related) > 0 {
					// Something that is no definition by its looks gives the name to the one in C.
					d.Unlocated = false
					d.Primary = d.Related[0]
					d.Primary.Text = "this function has the name for C"
					d.Related = []diag.Label{}
				}
				diags = append(diags, d)
				continue
			}
			why := rtir.OfSystem(s.name)
			if part, needs := library[s.name]; needs && why == "" {
				why = part.needs(s.name, on)
			}
			if why != "" {
				d.Message = "the C file `" + object.file.Shown + "` defines `" + s.name + "`, which belongs to the system"
				d.Notes = []string{why}
				d.Help = []string{"give it a name of its own, such as `" + prefixed(program, object.file, s.name) + "`"}
				diags = append(diags, files.located(object.file, s.name, d))
				continue
			}
			if !used[s.name] {
				if other, called, takes := takenElsewhere(made, i, s.name); takes {
					diags = append(diags, files.meansSystem(program, object.file, other, s.name, called, d))
				}
				continue
			}
			asks, held, elsewhere := false, true, diag.Label{}
			own := mir.Func{}
			for _, f := range program.Funcs {
				if f.Extern != s.name {
					continue
				}
				switch {
				case program.Packages[f.Pkg].Held:
					held, asks = true, true
				case program.Owner(f.Pkg) != object.file.Pkg:
					asks = true
					elsewhere = diag.Label{Span: f.Span, Text: "the package `" + program.Packages[f.Pkg].Name + "` declares it here"}
					if program.Packages[f.Pkg].Header != "" {
						elsewhere.Text = declaredHere(program, f)
					}
					held = false
				default:
					own = f
					held = held && asks
				}
			}
			if !asks && !held && !always[s.name] {
				// Only the package of the file declares it, and means this one.
				if called := calls[s.name]; s.form != unknownForm && (!sameForm(s.form, called.form) || s.way != called.way) {
					diags = append(diags, files.differs(program, object.file, s, called.form, own, program.OnlyInC(own)))
				} else if other, called, takes := takenElsewhere(made, i, s.name); takes {
					diags = append(diags, files.meansSystem(program, object.file, other, s.name, called, d))
				}
				continue
			}
			d.Message = "the C file `" + object.file.Shown + "` defines `" + s.name + "`, which other code of the program uses as well"
			switch {
			case elsewhere.Text != "":
				d.Related = append(d.Related, elsewhere)
				d.Notes = []string{"the linker would give that package the function of this file without a word, whatever it means by the name: the functions of a C file belong to the package that it is compiled with"}
				d.Help = append(d.Help, "or, where the other package means this function, declare it in the package `"+program.Packages[object.file.Pkg].Name+"` alone, and call it through that")
			default:
				d.Notes = []string{"cb may use the `" + s.name + "` of the C library in any program, and the linker would give it this one without a word"}
			}
			diags = append(diags, files.located(object.file, s.name, d))
		}
	}
	diag.Sort(diags)
	return files.file, diags
}

// namedForC returns the functions of a program that have a name for C, by their places in Funcs.
func namedForC(program mir.Program) []int32 {
	list := []int32{}
	for _, at := range mir.CalledByC(program) {
		if program.Funcs[at].Symbol != "" {
			list = append(list, at)
		}
	}
	return list
}

// neverReturning notes which functions of a program a C file declares as ones that never return, by their names for C,
// and reports whether nothing of the program said so before.
func neverReturning(program mir.Program, made []cObject) bool {
	found := false
	for _, at := range namedForC(program) {
		f := &program.Funcs[at]
		for _, object := range made {
			for _, s := range object.calls {
				if s.never && s.name == f.Symbol && !f.NoReturn {
					f.NoReturn, found = true, true
				}
			}
		}
	}
	return found
}

// standsFor reports whether a C file that cb wrote has the function with a name for C that takes or returns a struct,
// and hands its values to one of the program (see mir.CalledThroughC).
func standsFor(f mir.CFile, name string, on target.Target) bool {
	if on.System == "darwin" {
		name = "_" + name
	}
	return f.Text != "" && strings.Contains(f.Text, "\"cb:"+name+"\"") && strings.Contains(f.Text, " cb_border_")
}

// needs says why no other function may have a name that a part of the C library has, or asks for, where the library
// becomes a part of the program.
func (r reached) needs(name string, on target.Target) string {
	why := "the C library becomes a part of the program here, and "
	if on.Musl() {
		why = "the C library becomes a part of the program here, with the library of gcc that unwinds the stack, and "
	}
	switch {
	case r.by == "":
		return why + "has a `" + name + "` for its own use, in the place of which it would call this one: names that start with an underscore are those of the C library and of the compiler"
	case r.asks:
		return why + "the `" + r.by + "` in it needs the `" + name + "` of the library: the linker would give it this one without a word"
	}
	return why + "brings a `" + name + "` of its own with its `" + r.by + "`: the linker would refuse one of the two, or take this one for both"
}

// heading returns the first line of a function of the program.
func (p *pages) heading(f mir.Func) source.Span {
	line, _, _ := strings.Cut(p.file.Text[f.Span.Start:f.Span.End], "\n")
	line, _, _ = strings.Cut(line, "{")
	return source.Span{Start: f.Span.Start, End: f.Span.Start + len(strings.TrimRight(line, " \t\r"))}
}

// givenNames holds the names that functions of the program have for C to what the C library and the C files do with the same
// names: the C library may need the name for itself, a C file may call the function with other values than it takes,
// and one of another package may mean another function by it.
func (p *pages) givenNames(program mir.Program, own cRead, given map[string]int32, made []cObject, on target.Target, library map[string]reached) []diag.Diagnostic {
	diags := []diag.Diagnostic{}
	forms := map[string]string{}
	for _, s := range own.symbols {
		forms[s.name] = s.form
	}
	for _, object := range made {
		for _, s := range object.symbols {
			if standsFor(object.file, s.name, on) {
				forms[s.name] = s.form
			}
		}
	}
	for _, at := range namedForC(program) {
		f := program.Funcs[at]
		name := f.Name[strings.LastIndexByte(f.Name, '.')+1:]
		if part, needs := library[f.Symbol]; needs {
			diags = append(diags, diag.Diagnostic{
				Code:    diag.ExternReserved,
				Message: "`" + name + "` cannot have the name `" + f.Symbol + "` in C, which belongs to the system",
				Primary: diag.Label{Span: p.heading(f), Text: "this function has the name for C"},
				Notes:   []string{part.needs(f.Symbol, on)},
				Help:    []string{"choose another name: in C, a name that no library has often begins with that of the program"},
			})
			continue
		}
		for _, object := range made {
			if object.file.Text != "" && isOfCb(f.Symbol) {
				continue
			}
			elsewhere := program.Owner(f.Pkg) != object.file.Pkg
			for _, s := range object.calls {
				if s.name != f.Symbol {
					continue
				}
				fits := s.form == unknownForm || s.form != "" && s.way == "" && sameForm(forms[s.name], s.form)
				if !elsewhere && fits && !s.copied {
					continue
				}
				d := diag.Diagnostic{
					Code:    diag.ExternMismatch,
					Message: "C calls `" + s.name + "` with other values than `" + name + "` takes and returns",
					Primary: diag.Label{Span: p.heading(f), Text: "in C this is `" + spoken(forms[s.name]) + "`"},
					Related: []diag.Label{},
					Notes:   []string{"a call passes the values as the declaration in C says, and the function reads them as the program defines it, so it would find others than those that were passed"},
					Help:    []string{"let the two say the same, with the types of package `c`: a `long` is a `c.long`, a `char *` is an `unsafe.Ptr[c.char]`"},
				}
				called := "and called here as `" + spoken(s.form) + "`"
				if form, fits := prototype(program.Types, f); fits {
					d.Help = []string{"declare it in C as the program defines it: `" + form + "`"}
				} else if strings.Contains(spoken(forms[s.name])+spoken(s.form), "struct") {
					d.Primary.Text = "defined here with a struct that crosses by value"
					called = "and called here with other values, or for another result"
					d.Notes = append(d.Notes, "a struct is the same one on both sides where it has the same fields, in the same order, and C places them in the same way")
					d.Help = []string{"compare the fields of the struct and the other parameters with those in C, where a `long` is a `c.long`; or import the header that declares the struct, and use the one of that"}
				}
				switch {
				case s.copied:
					d.Code = diag.CSymbolTwice
					d.Message = "`" + s.name + "` is defined twice, by the program and in the C file `" + object.file.Shown + "`"
					d.Primary.Text = "this function has the name for C"
					called = "and defined here, as `inline`"
					d.Notes = []string{"C may run a body that is `inline` in the place of the function, or call the function, as it likes: which of the two runs would change with `-O`"}
					d.Help = []string{"only declare the function in C, without a body, or give one of the two another name"}
				case s.form == "":
					d.Message = "the C file `" + object.file.Shown + "` uses `" + s.name + "` as a variable, and it is a function of the program"
					d.Primary.Text = "this function has the name for C"
					called = "used as a variable here"
					d.Notes = []string{"the file would read and write the instructions of the function"}
				case s.way != "":
					d.Message = "the C file `" + object.file.Shown + "` does not call `" + s.name + "` in the way of C"
					d.Primary.Text = "this function has the name for C, and is called as every function of C"
					called = "called here with another way to pass its values, `" + attributeOf(s.way) + "`"
					d.Notes = []string{"both sides of a call have to agree in which registers the values lie, and a function of the program takes them as a function of C does that says nothing about it"}
					d.Help = []string{"take the attribute `" + attributeOf(s.way) + "` away from the declaration in C"}
				}
				if elsewhere {
					d.Code = diag.CSymbolTwice
					d.Message = "the C file `" + object.file.Shown + "`, of the package `" + program.Packages[object.file.Pkg].Name + "`, calls `" + s.name + "`, which is a function of the package `" + program.Packages[f.Pkg].Name + "`"
					d.Primary.Text = "`" + name + "` has the name for C"
					called = "called here"
					d.Notes = []string{"the linker would give that file this function without a word, whatever it means by the name: a function that has a name for C belongs to the C files that are compiled with its package"}
					d.Help = []string{"give the function to the package `" + program.Packages[object.file.Pkg].Name + "` as a value, a `c.Func`, which it hands to C; where the file means another function, give this one another name"}
				}
				span, found := p.call(object.file, s.name)
				if s.copied && !elsewhere {
					span, found = p.definition(object.file, s.name)
				}
				if found {
					d.Related = append(d.Related, diag.Label{Span: span, Text: called})
				} else if s.copied {
					d.Notes = append(d.Notes, "the body stands in a file that `"+object.file.Shown+"` includes")
				} else if !elsewhere && s.form != "" {
					d.Notes = append(d.Notes, "`"+object.file.Shown+"` calls it as `"+spoken(s.form)+"`, in a macro or in a file that it includes")
				}
				diags = append(diags, d)
				break
			}
		}
	}
	return diags
}

// prototype returns the declaration in C of a function of the program that C calls, and whether every type in it has a
// name in C that cb knows.
func prototype(T types.Table, f mir.Func) (string, bool) {
	fits := true
	written := func(t types.Type) string {
		name, stars := T.String(t), ""
		for strings.HasPrefix(name, "unsafe.Ptr[") {
			name, stars = strings.TrimSuffix(strings.TrimPrefix(name, "unsafe.Ptr["), "]"), stars+"*"
		}
		switch name {
		case "unsafe.Pointer":
			name, stars = "void", stars+"*"
		case "int8", "int16", "int32", "int64", "uint8", "uint16", "uint32", "uint64":
			name += "_t"
		case "byte":
			name = "uint8_t"
		case "float32":
			name = "float"
		case "float64":
			name = "double"
		case "bool":
		default:
			own, ofC := strings.CutPrefix(name, "c.")
			ofC = ofC && !strings.Contains(own, "[")
			if fits = fits && ofC; ofC {
				name = spelledInC(own)
			}
		}
		if stars != "" {
			return name + " " + stars
		}
		return name
	}
	gives := "void"
	if len(f.Results) == 1 {
		gives = written(f.Locals[f.Results[0]].Type)
	}
	takes := []string{}
	for _, param := range f.TakenByC() {
		takes = append(takes, written(f.Locals[param].Type))
	}
	if !strings.HasSuffix(gives, "*") {
		gives += " "
	}
	return gives + f.Symbol + "(" + listInC(takes) + ");", fits
}

// spelledInC returns how C writes a type of numbers of package `c`.
func spelledInC(name string) string {
	for _, short := range []struct{ name, long string }{
		{"uint", "unsigned int"}, {"ulong", "unsigned long"}, {"ushort", "unsigned short"}, {"uchar", "unsigned char"}, {"schar", "signed char"},
		{"longlong", "long long"}, {"ulonglong", "unsigned long long"},
	} {
		if name == short.name {
			return short.long
		}
	}
	return name
}

// isAround reports whether a C file has a function under a name because cb wrote it there for a call that only C can
// make.
func isAround(f mir.CFile, name string) bool { return f.Text != "" && isOfCb(name) }

func isOfCb(name string) bool {
	return strings.HasPrefix(name, "cb_passes_") || strings.HasPrefix(name, "cb_address_") || strings.HasPrefix(name, "cb_called_")
}

// formOf begins the names of the functions that show how a struct of a header is passed (see throughC).
const formOf = "cb_form_"

// otherForms reports each C file with several headers in which a struct of one of them is another one, or is passed in
// another way, than where its header is read by itself: something in the headers before it has changed that.
func (p *pages) otherForms(program mir.Program, made []cObject) []diag.Diagnostic {
	diags := []diag.Diagnostic{}
	alone := map[string]cSymbol{}
	for _, object := range made {
		for _, s := range object.calls {
			if strings.HasPrefix(s.name, formOf) && !object.file.Joins {
				alone[s.name] = s
			}
		}
	}
	for _, object := range made {
		for _, s := range object.calls {
			number, is := strings.CutPrefix(s.name, formOf)
			known, has := alone[s.name]
			if !is || !has || !object.file.Joins {
				continue // clang may have refused the header by itself, which is told of already
			}
			differs, kind := header.Differs(known.way, s.way), ""
			if differs == "" && known.form == s.form {
				continue
			}
			if differs == "" {
				differs = "C passes it to a function in another way there"
			}
			for _, line := range strings.Split(object.file.Text, "\n") {
				line, needs, _ := strings.Cut(line, writtenFor)
				if of, declares := strings.CutSuffix(line, " cb_s"+number+";"); declares {
					kind = strings.TrimPrefix(of, "typedef ")
					object.file.For = functionOf(program, needs, object.file.For)
				}
			}
			diags = append(diags, p.apart(program, object.file, otherBehind(kind, differs)))
			break
		}
	}
	diag.Sort(diags)
	return diags
}

// meansSystem completes the message on a name that a C file defines, and that a C file of another package takes from the
// system: called is the function that this one calls, as takenElsewhere gives it.
func (p *pages) meansSystem(program mir.Program, f mir.CFile, other mir.CFile, name string, called string, d diag.Diagnostic) diag.Diagnostic {
	d.Message = "the C file `" + f.Shown + "` defines `" + name + "`, and `" + other.Shown + "`, of the package `" + program.Packages[other.Pkg].Name + "`, means the one of the system"
	label := "this means the one of the system"
	switch called {
	case "":
		d.Notes = []string{"clang has `" + other.Shown + "` call `" + name + "` for something that the file writes in another way, and the linker would give it this one without a word: what a C file defines without `static` has one name for the whole program"}
	case name:
		d.Notes = []string{"`" + other.Shown + "` has the declaration from a header outside of the program, and the linker would give it this one without a word: what a C file defines without `static` has one name for the whole program"}
		d.Help = append(d.Help, "or, where the other file means this one, let it include a header of the package `"+program.Packages[f.Pkg].Name+"` that declares it")
	default:
		label = "clang may call the `" + name + "` of the system here"
		d.Notes = []string{"clang writes a call of `" + name + "` for one of `" + called + "` where it does the same, and the linker would give `" + other.Shown + "` this one without a word: what a C file defines without `static` has one name for the whole program"}
	}
	if span, found := p.call(other, called); found && called != "" {
		d.Related = append(d.Related, diag.Label{Span: span, Text: label})
	}
	return p.located(f, name, d)
}

// takenElsewhere returns the C file of another package that takes a name from the system, where the C file
// at an index of those that were made defines it, and the function that it calls: the one of that name, or
// one in the place of which clang may put it. It is empty where clang calls the function and no one knows
// for what.
func takenElsewhere(made []cObject, at int, name string) (mir.CFile, string, bool) {
	from := rtir.InPlaceOf(name)
	for _, object := range made {
		if object.file.Pkg == made[at].file.Pkg {
			continue
		}
		for _, taken := range object.taken {
			if taken == name {
				return object.file, name, true
			}
		}
		for _, taken := range object.taken {
			// With `_FORTIFY_SOURCE` a call of `printf` is one of `__printf_chk`.
			plain := strings.TrimSuffix(strings.TrimPrefix(taken, "__"), "_chk")
			for _, called := range from {
				if plain == called {
					return object.file, called, true
				}
			}
		}
		for _, written := range object.written {
			if written == name {
				return object.file, "", true
			}
		}
	}
	return mir.CFile{}, "", false
}

// reserved returns the names that the C library needs for itself where it becomes a part of the program:
// those that the parts of it ask for which the program takes, and those that start with an underscore. A
// C file that defines one would be called by the C library. In a program that is linked to the C library
// of its system the two do not meet. asked has the names that the program asks for without its C files.
func reserved(opts Options, clang toolchain.Clang, musl toolchain.Musl, program mir.Program, made []cObject, asked []string) map[string]reached {
	found := map[string]reached{}
	named := namedForC(program)
	defines := len(named) > 0
	for _, object := range made {
		defines = defines || len(object.symbols) > 0
	}
	path := ""
	switch {
	case !defines:
	case musl.Libraries != "":
		path = filepath.Join(musl.Libraries, "libc.a")
	case musl.Own:
		path = clang.FileOf("libc.a")
	case opts.Target.WASI:
		if sysroot, diags := toolchain.FindWASISysroot(); len(diags) == 0 {
			path = filepath.Join(sysroot.Path, "lib", sysroot.Triple, "libc.a")
		}
	}
	if path == "" {
		return found
	}
	text, err := host.ReadFile(path)
	if err != nil {
		// The linker says so.
		return found
	}
	// A program is started and ended by these.
	all := []string{"__libc_start_main", "__main_void", "__wasi_proc_exit", "exit"}
	all = append(all, asked...)
	all = append(all, rtir.InAnyProgram(opts.Target)...)
	own := map[string]bool{}
	for _, at := range named {
		own[program.Funcs[at].Symbol] = true
	}
	for _, object := range made {
		all = append(all, object.asks...)
		for _, s := range object.symbols {
			own[s.name] = true
		}
	}
	found = map[string]reached{}
	unwinder := []string{}
	for _, name := range []string{"libgcc_eh.a", "libgcc.a"} {
		// A static program has these two of gcc as well, for its panics and its numbers, and they ask the C
		// library for more.
		switch {
		case musl.Libraries != "":
			unwinder = append(unwinder, filepath.Join(musl.Unwinder, name))
		case musl.Own:
			unwinder = append(unwinder, clang.FileOf(name))
		}
	}
	for _, path := range unwinder {
		archive, err := host.ReadFile(path)
		if err != nil {
			continue
		}
		for name, part := range reachedFrom(archive, all, own) {
			if part.asks {
				found[name] = part
			}
		}
	}
	for _, name := range sortedNames(found) {
		all = append(all, name)
	}
	for name, part := range reachedFrom(text, all, own) {
		found[name] = part
	}
	for _, object := range made {
		for _, s := range object.symbols {
			if _, known := found[s.name]; !known && strings.HasPrefix(s.name, "_") && inArchive(text, s.name) {
				found[s.name] = reached{}
			}
		}
	}
	return found
}

func sortedNames(found map[string]reached) []string {
	names := []string{}
	for name := range found {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// inArchive reports whether an archive defines a name.
func inArchive(archive string, name string) bool {
	for _, member := range membersOf(archive) {
		if !strings.Contains(member, name) {
			continue
		}
		for _, d := range namesOf(member).defines {
			if d.name == name {
				return true
			}
		}
	}
	return false
}

// differs reports a function of C that the package of its file declares with other parameters or another
// result than it has there. form is what the program passes and expects, and byValue says that a struct is among it.
func (p *pages) differs(program mir.Program, f mir.CFile, s cSymbol, form string, declared mir.Func, byValue bool) diag.Diagnostic {
	d := diag.Diagnostic{
		Code:    diag.ExternMismatch,
		Message: "the C function `" + s.name + "` does not take and return what this declaration says",
		Primary: diag.Label{Span: declared.Span, Text: "declared here: the program calls it as `" + spoken(form) + "`"},
		Related: []diag.Label{},
		Notes:   []string{"a call passes the values as the declaration says, and the function reads them as it was compiled, so it would find others than those that were passed"},
		Help:    []string{"declare it as C does, with the types of package `c`: a `long` is a `c.long`, a `char *` is an `unsafe.Ptr[c.char]`"},
	}
	defined := "and defined here as `" + spoken(s.form) + "`"
	switch {
	case s.form != "" && s.way != "":
		d.Message = "the C function `" + s.name + "` is not called in the way of C"
		d.Primary.Text = "declared here, and called as every function of C"
		defined = "defined here with another way to pass its values, `" + attributeOf(s.way) + "`"
		d.Notes = []string{"both sides of a call have to agree in which registers the values lie, and an `extern` function is called as C calls a function that says nothing about it"}
		d.Help = []string{"take the attribute `" + attributeOf(s.way) + "` away from `" + s.name + "`", "or write a function of C without it, which calls this one, and declare that"}
	case s.form == "":
		d.Message = "`" + s.name + "` is a variable of C, and declared here as a function"
		defined = "defined here as a variable"
		d.Notes = []string{"a call would run what lies in the variable"}
		d.Help = []string{"write a function of C that returns the variable or its address, and declare that one"}
	case byValue:
		// What a struct goes over as has little to do with what either side writes.
		d.Primary.Text = "declared here with a struct that crosses by value"
		defined = "and defined here with other parameters, or another result"
		d.Notes = append(d.Notes, "a struct is the same one on both sides where it has the same fields, in the same order, and C places them in the same way")
		d.Help = []string{"compare the fields of the struct and the other parameters with those in C, where a `long` is a `c.long`; or import the header that declares the function, and cb reads them there", "where C takes a pointer to the struct, declare an `unsafe.Ptr` to it"}
		if place, ofResult := placeInC(s.form, form); place > 8 && sameForm(withoutPlaces(s.form), withoutPlaces(form)) {
			defined = "and defined here with a struct that C puts at another place in memory"
			d.Notes[1] = "the struct has the same bytes on both sides, and C has it at an address that is a multiple of " + strconv.FormatInt(place, 10) + ", as `_Alignas` says it: so it lies elsewhere among the parameters"
			d.Help = []string{"write a function of C that takes the address of the struct, copies it and calls this one, and declare that"}
			if ofResult {
				d.Notes[1] = "the struct has the same bytes on both sides, and C has it at an address that is a multiple of " + strconv.FormatInt(place, 10) + ", as `_Alignas` says it: what writes the result may rely on that"
				d.Help = []string{"write a function of C that is given an address, calls this one and copies the result there, and declare that"}
			}
		}
	case strings.Contains(spoken(s.form), "struct"):
		d.Help = []string{"declare the struct that C takes or returns by value, with the same fields in the same order, and name it in the declaration; or import the header that declares the function"}
	}
	if h := program.Packages[declared.Pkg].Header; h != "" && s.way == "" && s.form != "" {
		d.Notes = append(d.Notes, "the declaration is that of the header `"+h+"`, and the C file defines the function without including it, or with other macros")
		d.Help = []string{"include the header in the C file, and clang says where the two differ"}
	}
	if span, found := p.definition(f, s.name); found {
		d.Related = append(d.Related, diag.Label{Span: span, Text: defined})
	} else if s.form != "" {
		d.Notes = append(d.Notes, "`"+f.Shown+"` defines it as `"+spoken(s.form)+"`")
	}
	return d
}

// spoken writes what a function takes and gives back as the messages of WebAssembly do, `(i32, f64) ->
// i64`, with a `u` for an integer that is widened without a sign.
func spoken(form string) string {
	takes, gives, returns := strings.Cut(form, " -> ")
	parts := []string{}
	for _, part := range parted(strings.TrimPrefix(takes, "(")) {
		if strings.Contains(part, " sret(") {
			// Room for the result, whose address goes over as the first parameter.
			gives, returns = "{", true
			continue
		}
		parts = append(parts, spokenType(part))
	}
	out := "(" + strings.Join(parts, ", ") + ")"
	if returns {
		out += " -> " + spokenType(gives)
	}
	return out
}

func spokenType(part string) string {
	kind := wordsOf(part)[0]
	switch {
	case strings.Contains(part, "byval(") || strings.ContainsAny(kind, "%{[<"):
		return "struct"
	case strings.HasSuffix(part, " zeroext"):
		return "u" + strings.TrimPrefix(kind, "i")
	case kind == "double":
		return "f64"
	case kind == "float":
		return "f32"
	case kind == "ptr":
		return "pointer"
	}
	return kind
}

// prefixed offers a name that has the package in it.
func prefixed(program mir.Program, f mir.CFile, name string) string {
	pkg := program.Packages[f.Pkg].Name
	out := ""
	for i := 0; i < len(pkg); i++ {
		if isWordByte(pkg[i]) && pkg[i] < 0x80 {
			out += pkg[i : i+1]
		} else {
			out += "_"
		}
	}
	return out + "_" + name
}

// located gives a message the place where a C file defines a name.
func (p *pages) located(f mir.CFile, name string, d diag.Diagnostic) diag.Diagnostic {
	span, found := p.definition(f, name)
	d.Primary.Span = span
	d.Unlocated = !found
	return d
}

// call returns the first place in the functions of a C file that names a function or a variable.
func (p *pages) call(f mir.CFile, name string) (source.Span, bool) {
	part, read := p.page(f.Path, f.Shown)
	if !read {
		return source.Span{}, false
	}
	at, found := calls(part.Text, name)
	return source.Span{Start: part.Start + at, End: part.Start + at + len(name)}, found
}

// definition returns where a C file defines a name, or where it gives the name to a function that it calls
// by another one: `__asm__("name")`.
func (p *pages) definition(f mir.CFile, name string) (source.Span, bool) {
	part, read := p.page(f.Path, f.Shown)
	if !read {
		return source.Span{}, false
	}
	at, _, found := defines(part.Text, name)
	for from := 0; !found && strings.Contains(part.Text, "asm"); {
		next := strings.Index(part.Text[from:], "\""+name)
		if next < 0 {
			break
		}
		at = from + next + 1
		from = at + len(name)
		found = from < len(part.Text) && !isWordByte(part.Text[from])
	}
	return source.Span{Start: part.Start + at, End: part.Start + at + len(name)}, found
}
