package header

import (
	"strconv"
	"strings"
	"unicode"
)

// Name is a name that a program takes from a header: how the program writes it, and how C does. `stat`
// may be a function and a struct in C, so a tag is written with its kind before it, as in `struct_stat`.
// A name that is a keyword of comeback has a `_` at its end, as in `select_`.
type Name struct {
	Written string
	C       string // `struct stat`, `select`
	Tag     bool
	Given   bool // a function of the program has it for C: what the header says of it is compared, and not taken
}

// The forms in which the asking file asks for a name, each on a line of its own. A name can be asked for
// only in the forms that fit what it is, so clang says what it is by the lines that it refuses: a type
// goes with the last form alone, a function and a variable with the first, a constant with the second and the
// third. A name that is given is asked for in the form asGiven alone, on the line of asNumber, behind one that takes a
// macro of that name away.
const (
	asPlace  = iota // __auto_type cb_asks_a1 = &(N);
	asNumber        // enum { cb_asks_e1 = (N) } cb_asks_v1;
	asValue         // __auto_type cb_asks_q1 = (N);
	asType          // N *cb_asks_y1;
	forms

	asGiven = asNumber
)

// ours begins each name that cb declares behind a header.
const ours = "cb_asks_"

// changing has the words of C that mean something else wherever and whenever they are read, and when. Asked for
// by cb, each would say where and when cb asks.
var changing = []struct{ word, when string }{
	{"__DATE__", "at another time"},
	{"__TIME__", "at another time"},
	{"__TIMESTAMP__", "at another time"},
	{"__FILE__", "in another file"},
	{"__FILE_NAME__", "in another file"},
	{"__BASE_FILE__", "in another file"},
	{"__INCLUDE_LEVEL__", "in another file"},
	{"__LINE__", "in another line"},
	{"__COUNTER__", "each time it is read"},
	{"__func__", "in another function"},
	{"__FUNCTION__", "in another function"},
	{"__PRETTY_FUNCTION__", "in another function"},
	{"__builtin_FILE", "in another file"},
	{"__builtin_FILE_NAME", "in another file"},
	{"__builtin_LINE", "in another line"},
	{"__builtin_COLUMN", "in another line"},
	{"__builtin_FUNCTION", "in another function"},
}

// texts is how many of them, from the first on, stand for a text in C.
const texts = 6

// never is what each of these words stands for in the asking file: a number that clang refuses wherever it stands
// as one. A macro can make a text of it all the same, whose length is a number like any other, or a part of a name that
// chooses what the macro stands for. So clang writes out what such a macro stands for before anything is asked (see
// Expand). There each word stands for marker, with its place in changing and a `_` behind it, between two brackets: C
// can put nothing together with a bracket, and clang says where a macro tries to. `_Pragma` stands for pragma there, in
// the same brackets.
const (
	never  = "0cb_changes"
	marker = ours + "changes_"
	pragma = ours + "pragma_"
	out    = ours + "out"
)

// What is wrong with a macro that is never asked for, besides the words of changing.
const (
	unclear = -1 // clang did not say what it stands for
	unended = -2 // it opens a bracket that it does not close, or closes one that it did not open
	several = -4 // a comma stands in it outside of brackets
	pragmas = -3 // it holds a `_Pragma` that may give another name another meaning
)

// End is the line behind a header after which nothing of the header reaches what follows. An attribute at the end of
// a header, such as `__attribute__((noreturn))`, would otherwise hold for the first function that cb writes there.
const End = "typedef int " + ours + "open;"

// ends are lines that clang refuses behind a header that leaves something open: a declaration without its `;`, or a
// bracket. Without them, the header would take the line that asks for the first name into that.
var ends = []string{End, "static int " + ours + "ends(void) { return 0; }"}

// firstWord is the line of the asking file on which the first word that changes gets its other meaning, behind the
// line that includes the header and those that show its end. firstLine is the one on which the first form of the first
// name stands, behind a line for each of these words. firstOut is the line of the file of Expand that has the first
// macro, behind two lines more. Each macro has two lines there.
var (
	firstWord = 2 + len(ends)
	firstLine = firstWord + len(changing)
	firstOut  = firstLine + 2
)

// Alone returns the file of C that includes a header and asks for nothing.
func Alone(include string) string {
	return "#include " + include + "\n" + strings.Join(ends, "\n") + "\n"
}

// Ask returns the file of C that asks for names, and of how many bytes the place of each of some types is a
// multiple (see Placed). include is the line that includes the header, as `"x.h"` or `<x.h>`. The lines in
// refused, which clang refused in the run before, are left empty, so that each other one keeps its place.
func Ask(include string, names []Name, placed []string, refused map[int]bool) string {
	var b strings.Builder
	b.WriteString(Alone(include))
	for i, c := range changing {
		// The header itself stands above, and was read with what C means by the word. A header may forbid every
		// use of one behind it, with `#pragma GCC poison`.
		if !refused[firstWord+i] {
			b.WriteString("#define " + c.word + " " + never)
		}
		b.WriteString("\n")
	}
	for i, n := range names {
		number := strconv.Itoa(i)
		for form := range forms {
			line := ""
			switch {
			case refused[lineOf(i, form)] || n.Tag && form != asType && form != asPlace:
			case n.Tag && form == asPlace:
				// The header may have a macro of the same name, which `struct` in front of it does not keep away.
				_, tag, _ := strings.Cut(n.C, " ")
				line = "#undef " + tag
			case n.Given && form == asPlace:
				line = "#undef " + n.C
			case n.Given && form != asGiven:
			case form == asType:
				line = n.C + " *" + ours + "y" + number + ";"
			case form == asPlace || n.Given:
				line = "__auto_type " + ours + "a" + number + " = &(" + n.C + ");"
			case form == asNumber:
				line = "enum { " + ours + "e" + number + " = (" + n.C + ") } " + ours + "v" + number + ";"
			default:
				line = "__auto_type " + ours + "q" + number + " = (" + n.C + ");"
			}
			b.WriteString(line + "\n")
		}
	}
	for i, t := range placed {
		if number := strconv.Itoa(i); strings.HasPrefix(t, "#") {
			b.WriteString(t)
		} else if !refused[lineOf(len(names), 0)+i] {
			b.WriteString(t + " *" + ours + "t" + number + "; unsigned long " + ours + "k" + number + " = _Alignof(" + t + ");")
		}
		b.WriteString("\n")
	}
	return b.String()
}

// Expand returns the file of C in which clang writes out what the macros among the names stand for, where their text
// alone does not say whether that changes, or whether it ends: each between two words of cb. It is empty where there is
// no such macro. A header that forbids one of the words behind it makes clang refuse the line that gives it another
// meaning, which it does all the same.
//
// Each macro is written out twice. What a macro is given is written out by itself, so one that ends in an open call
// takes nothing of what follows it, and clang says so. But what comes out of that is read for macros once more, which
// may find a call that C never makes. So the macro stands there a second time as a program has it, with brackets behind
// it that would end such a call.
func Expand(include string, names []Name, s Scan) string {
	var b strings.Builder
	for i, n := range names {
		if s.needsClang(n) {
			number := strconv.Itoa(i)
			b.WriteString(out + "(" + number + ", " + n.C + ")\n")
			b.WriteString(ours + "reads_" + number + "_ " + n.C + " " + ours + "read_" + number + "_ " + strings.Repeat(")", 32) + "\n")
		}
	}
	if b.Len() == 0 {
		return ""
	}
	words := ""
	for i, c := range changing {
		words += "#define " + c.word + " [" + marker + strconv.Itoa(i) + "_]\n"
	}
	words += "#define _Pragma [" + pragma + "]\n"
	words += "#define " + out + "(n, ...) " + ours + "from_##n##_ __VA_ARGS__ " + ours + "to_##n##_\n"
	return Alone(include) + words + b.String()
}

// WithExpanded returns the scan with what clang wrote for the file of Expand. wrong has what it refused there, by the
// line.
func (s Scan) WithExpanded(names []Name, text string, wrong map[int]string) Scan {
	s.changes = map[string]int{}
	line := firstOut
	for i, n := range names {
		if !s.needsClang(n) {
			continue
		}
		for _, words := range [][]string{{"from_", "to_"}, {"reads_", "read_"}} {
			number := strconv.Itoa(i) + "_"
			_, rest, begins := strings.Cut(text, ours+words[0]+number)
			stands, behind, ends := strings.Cut(rest, ours+words[1]+number)
			why, is := s.refusedAs(n.C, wrong[line])
			line++
			switch {
			case is:
			case !begins || !ends:
				why, is = unclear, true
			default:
				why, is = judged(stands)
			}
			if _, known := s.changes[n.C]; is && !known {
				s.changes[n.C] = why
			}
			if begins && ends {
				text = behind
			}
		}
	}
	return s
}

// refusedAs returns what is wrong with a macro by what clang refuses in the line that writes it out, if it refuses
// something there.
func (s Scan) refusedAs(name string, said string) (int, bool) {
	is := false
	for _, message := range strings.Split(said, "\n") {
		formed, pasted := strings.CutPrefix(message, "pasting formed '")
		formed, _, _ = strings.Cut(formed, "', ")
		switch {
		case message == "" || message == "attempt to use a poisoned identifier":
			// The header forbids the word, which has its other meaning all the same.
		case strings.HasPrefix(message, "unterminated "):
			return unended, true
		case pasted && (strings.HasSuffix(formed, "[") || strings.HasPrefix(formed, "]")):
			_, words := s.look(name)
			return pastedOf(words, strings.TrimSuffix(formed, "[")), true
		default:
			is = true
		}
	}
	return unclear, is
}

// pastedOf returns the word that a macro has put together with something, of all words in it that change: their places
// in changing. Only what may stand in front of a text goes together with one, and any name with a number or a name.
func pastedOf(words []int, front string) int {
	text := front == "L" || front == "u" || front == "U" || front == "u8"
	for _, builtin := range []bool{false, true} {
		for _, word := range words {
			if strings.HasPrefix(changing[word].word, "__builtin_") == builtin && (builtin || text == (word < texts)) {
				return word
			}
		}
	}
	if len(words) == 0 {
		return unclear
	}
	return words[0]
}

// judged returns what is wrong with a macro by what clang wrote for it, if something is.
func judged(stands string) (int, bool) {
	tokens := tokensOf(stands)
	for i, t := range tokens {
		if start := strings.Index(t.text, marker); start >= 0 {
			number, _, _ := strings.Cut(t.text[start+len(marker):], "_")
			if word, err := strconv.Atoi(number); err == nil && word >= 0 && word < len(changing) {
				return word, true
			}
			return unclear, true
		}
		if strings.Contains(t.text, pragma) && (t.text != pragma || i+3 >= len(tokens) || !aboutWarnings(tokens[i+3].text)) {
			return pragmas, true
		}
	}
	if ends, single := finished(tokens); !ends {
		return unended, true
	} else if !single {
		return several, true
	}
	return 0, false
}

// aboutWarnings reports whether the text that `_Pragma` has only says of what clang warns.
func aboutWarnings(text string) bool {
	words := strings.Fields(strings.Trim(text, "\""))
	if len(words) < 2 || words[0] != "GCC" && words[0] != "clang" {
		return false
	}
	return words[1] == "diagnostic" || strings.HasPrefix(words[1], "warning")
}

// Changes writes what WithExpanded and WithNever found, to be kept, and WithChanges reads it.
func (s Scan) Changes() string {
	text := ""
	for _, name := range keys(s.changes) {
		text += name + "=" + strconv.Itoa(s.changes[name]) + " "
	}
	for _, pointer := range keys(s.never) {
		if pointer != "" {
			text += "!" + pointer + " "
		}
	}
	return text
}

// WithChanges returns the scan with what Changes wrote, which may stand between words of another kind.
func (s Scan) WithChanges(text string) Scan {
	s.changes, s.never = map[string]int{}, map[string]bool{}
	for _, part := range strings.Fields(text) {
		if pointer, is := strings.CutPrefix(part, "!"); is {
			s.never[pointer] = true
			continue
		}
		name, number, is := strings.Cut(part, "=")
		if why, err := strconv.Atoi(number); is && err == nil {
			s.changes[name] = why
		}
	}
	return s
}

// NotAsked returns the lines of the asking file that are never written: what follows them would mean something else,
// or the answer would be about the asking file.
func NotAsked(names []Name, s Scan) map[int]bool {
	lines := map[int]bool{}
	for i, n := range names {
		if _, is := s.changes[n.C]; is && !n.Tag && !n.Given {
			leaveOut(lines, i)
		}
	}
	return lines
}

// leaveOut marks each line that asks what a name is as one that is not there.
func leaveOut(lines map[int]bool, name int) {
	for form := range forms {
		lines[lineOf(name, form)] = true
	}
}

// lineOf returns the line of the asking file that asks for a name in a form.
func lineOf(name int, form int) int {
	return firstLine + name*forms + form
}

// Asks reports whether a line of the asking file is one that clang may refuse: it asks for something, or gives a
// word its other meaning. Another line that clang refuses is that of the header itself.
func Asks(names []Name, placed []string, line int) bool {
	return line >= firstWord && line < lineOf(len(names), 0)+len(placed)
}

// goKeywords has the keywords that comeback has from Go. The words that comeback adds are names wherever
// the grammar does not expect them, so C may have them.
var goKeywords = []string{"break", "case", "chan", "const", "continue", "default", "defer", "else", "fallthrough", "for", "func", "go", "goto", "if", "import",
	"interface", "map", "package", "range", "return", "select", "struct", "switch", "type", "var"}

func isKeyword(name string) bool {
	for _, k := range goKeywords {
		if k == name {
			return true
		}
	}
	return false
}

// isName reports whether comeback can write a name of C. C has names with a `$`, with signs of Unicode that are
// neither letters nor digits, such as the dot in `l·l`, and with a digit of another script at their start. A `_` alone
// is a name in C, and none here.
func isName(name string) bool {
	return name != "_" && strings.IndexFunc(name, isNoLetter) < 0 && strings.IndexFunc(name, unicode.IsDigit) != 0
}

func isNoLetter(r rune) bool {
	return r != '_' && !unicode.IsLetter(r) && !unicode.IsDigit(r)
}

// Writable returns a name of C as a program writes it.
func Writable(name string) string {
	if isKeyword(name) {
		return name + "_"
	}
	return name
}

// Named returns the names of C that a program means with the names that it writes behind the one of the
// header, and those that it gives to functions of its own, which are written as C has them. Such a name is asked for in
// a form of its own, also where the program takes something else with the same name. The tags and these come last: a
// macro with the name of one is taken away where it is asked for.
func Named(written []string, given []string, s Scan) []Name {
	names := []Name{}
	for _, w := range written {
		n := Name{Written: w, C: w}
		kind, tag, is := strings.Cut(w, "_")
		if is && (kind == "struct" || kind == "union" || kind == "enum") && s.tags[kind+" "+tag] {
			n.C, n.Tag = kind+" "+tag, true
		} else if bare := strings.TrimSuffix(w, "_"); bare != w && isKeyword(bare) && (!s.words[w] || !s.knows(w) && s.knows(bare)) {
			n.C = bare
		}
		names = append(names, n)
	}
	// The type of a constant is asked for with it.
	asked := map[string]bool{}
	for _, n := range names {
		asked[n.Written] = true
	}
	for i := 0; i < len(names); i++ {
		of := s.enums[names[i].C]
		if of == "" || asked[of] || !isName(of) {
			continue
		}
		asked[of] = true
		n := Name{Written: of, C: of}
		if tag, is := strings.CutPrefix(of, "enum_"); is && s.tags["enum "+tag] {
			n.C, n.Tag = "enum "+tag, true
		}
		names = append(names, n)
	}
	for _, name := range given {
		if name == "_" {
			continue
		}
		written := Writable(name)
		if !isName(written) {
			written = "given" // a name with a `$` in it
		}
		for asked[written] {
			written += "_"
		}
		asked[written] = true
		names = append(names, Name{Written: written, C: name, Given: true})
	}
	sorted := []Name{}
	for _, last := range []bool{false, true} {
		for _, n := range names {
			if (n.Tag || n.Given) == last {
				sorted = append(sorted, n)
			}
		}
	}
	return sorted
}
