package build

import (
	"strconv"
	"strings"

	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/source"
)

// cSymbol is a name that a C file, or the program itself, has for the linker.
type cSymbol struct {
	name string
	// form is what a function takes and gives back, in the types of LLVM: `(i32, ptr) -> i64`. It is
	// empty for a variable.
	form string
}

// cRead is what the IR of a C file says of it.
type cRead struct {
	symbols  []cSymbol // what it defines for the whole program
	uses     []cSymbol // what it asks of others
	assembly bool      // it holds assembly
	options  bool      // it holds an option for the linker
}

// readIR reads the lines of LLVM IR that say what a file defines and what it uses. clang writes each
// function and each variable on a line of its own, from the first column.
func readIR(ir string) cRead {
	read := cRead{symbols: []cSymbol{}, uses: []cSymbol{}}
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
		switch line[0] {
		case 'd':
			defines, declares := strings.HasPrefix(line, "define "), strings.HasPrefix(line, "declare ")
			if !defines && !declares {
				continue
			}
			s, linkage := function(line)
			switch {
			case s.name == "" || strings.HasPrefix(s.name, "llvm."):
			case declares:
				read.uses = append(read.uses, s)
			case !linkage.hidden:
				read.symbols = append(read.symbols, s)
			}
		case '@':
			name, rest := irName(line)
			rest = strings.TrimPrefix(strings.TrimLeft(rest, " "), "= ")
			linkage := linkageOf(rest)
			switch {
			case name == "" || strings.HasPrefix(name, "llvm."):
			case linkage.elsewhere:
				read.uses = append(read.uses, cSymbol{name: name})
			case !linkage.hidden:
				read.symbols = append(read.symbols, cSymbol{name: name})
			}
		case 'm':
			read.assembly = read.assembly || strings.HasPrefix(line, "module asm ")
		case ' ':
			read.assembly = read.assembly || strings.Contains(line, " asm ") && callsAssembly(line)
		case '!':
			read.options = read.options || strings.HasPrefix(line, "!llvm.dependent-libraries = !{!") || strings.HasPrefix(line, "!llvm.linker.options = !{!")
		}
	}
	return read
}

// callsAssembly reports whether a line of IR calls a piece of assembly, and does not only have the word
// in a name or in a text.
func callsAssembly(line string) bool {
	before, _, _ := strings.Cut(line, " asm ")
	return strings.Count(before, "\"")%2 == 0 && (strings.Contains(before, "call ") || strings.Contains(before, "callbr ") || strings.Contains(before, "invoke "))
}

// linkage says how far a name of the IR reaches.
type linkage struct {
	hidden    bool // no other file has it
	elsewhere bool // another file defines it
}

// linkageOf reads the words that stand before a function or behind the name of a variable.
func linkageOf(words string) linkage {
	word, _, _ := strings.Cut(words, " ")
	switch word {
	case "internal", "private", "available_externally":
		return linkage{hidden: true}
	case "external", "extern_weak":
		return linkage{elsewhere: true}
	}
	return linkage{}
}

// irName reads the name at the start of a text, `@name` or `@"a name"`, and returns it as C has it, with
// the text behind it. A name that a header writes for the linker itself starts with the byte 1, and on
// macOS with a `_` behind it.
func irName(text string) (string, string) {
	if !strings.HasPrefix(text, "@") {
		return "", text
	}
	text = text[1:]
	name := ""
	if quoted, is := strings.CutPrefix(text, "\""); is {
		end := strings.IndexByte(quoted, '"')
		if end < 0 {
			return "", text
		}
		name, text = quoted[:end], quoted[end+1:]
		if given, is := strings.CutPrefix(name, "\\01"); is {
			name = strings.TrimPrefix(given, "_")
		}
		return name, text
	}
	end := 0
	for end < len(text) && (isWordByte(text[end]) || text[end] == '.' || text[end] == '$' || text[end] == '-') {
		end++
	}
	return text[:end], text[end:]
}

// function reads a line that defines or declares a function.
func function(line string) (cSymbol, linkage) {
	at := strings.IndexByte(line, '@')
	if at < 0 {
		return cSymbol{}, linkage{}
	}
	_, before, _ := strings.Cut(line[:at], " ")
	name, rest := irName(line[at:])
	if !strings.HasPrefix(rest, "(") {
		return cSymbol{}, linkage{}
	}
	takes := []string{}
	for _, part := range parted(rest[1:]) {
		takes = append(takes, irType(part))
	}
	gives := irType(before)
	form := "(" + strings.Join(takes, ", ") + ")"
	if gives != "void" {
		form += " -> " + gives
	}
	return cSymbol{name: name, form: form}, linkageOf(before)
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
// in which a function is called, so these words are kept.
func irType(text string) string {
	kind, extra := "", ""
	for _, part := range wordsOf(text) {
		switch {
		case part == "signext" || part == "zeroext" || strings.HasPrefix(part, "byval(") || strings.HasPrefix(part, "sret("):
			extra += " " + part
		case kind == "" && startsType(part):
			kind = part
		}
	}
	if kind == "i1" {
		// A _Bool, which goes over as a byte does.
		kind = "i8"
	}
	return kind + extra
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
	return ir[:at] + strconv.Quote(name) + ir[at+end:]
}

// listed writes the names that a C file defines as a text that is kept with its object, and unlisted
// reads it.
func listed(symbols []cSymbol) string {
	var b strings.Builder
	for _, s := range symbols {
		b.WriteString(s.name + "\t" + s.form + "\n")
	}
	return b.String()
}

func unlisted(text string) []cSymbol {
	symbols := []cSymbol{}
	for _, line := range strings.Split(text, "\n") {
		if name, form, is := strings.Cut(line, "\t"); is {
			symbols = append(symbols, cSymbol{name: name, form: form})
		}
	}
	return symbols
}

// unasked has the functions of the C library that the machine code of a program calls where nothing in
// its IR names them.
var unasked = []string{"memcpy", "memmove", "memset", "memcmp", "bcmp", "bzero", "strlen", "fmod", "fmodf", "pow", "powf", "sqrt", "sqrtf", "floor", "ceil", "trunc", "round", "exp", "log", "sin", "cos", "abort"}

// disagreements reports where the C files of a program and the rest of it do not fit together. A name
// that a package declares with `extern` and that its C file defines has to take and return the same in
// both. And a name that a C file defines may be defined nowhere else: in another C file, in the program that
// cb makes, or in the C library, where the program calls the function of that name. A linker says nothing of the last. It gives every caller the one of the C file, and a file
// that defines `write` then changes what every program prints that imports its package. ir is the IR of
// the program, and the file returned has the C files that are shown.
func disagreements(program mir.Program, file source.File, ir string, made []cObject) (source.File, []diag.Diagnostic) {
	diags := []diag.Diagnostic{}
	if len(made) == 0 {
		return file, diags
	}
	files := pages{file: file}
	own := readIR(ir)
	defined, used, forms := map[string]bool{}, map[string]bool{}, map[string]string{}
	for _, s := range own.symbols {
		defined[s.name] = true
	}
	for _, s := range own.uses {
		used[s.name] = true
		forms[s.name] = s.form
	}
	for _, name := range unasked {
		used[name] = true
	}
	first := map[string]int{}
	const most = 10
	for i, object := range made {
		for _, s := range object.symbols {
			if len(diags) == most {
				return files.file, diags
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
			if other, twice := first[s.name]; twice {
				d.Message = "`" + s.name + "` is defined in two C files, `" + made[other].file.Shown + "` and `" + object.file.Shown + "`"
				d.Primary.Text = "defined here"
				d.Notes = []string{"what a C file defines without `static` has one name for the whole program, so two files that define the same name cannot be linked"}
				if span, found := files.definition(made[other].file, s.name); found {
					d.Related = append(d.Related, diag.Label{Span: span, Text: "and here"})
				}
				diags = append(diags, files.located(object.file, s.name, d))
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
				diags = append(diags, files.located(object.file, s.name, d))
				continue
			}
			if !used[s.name] {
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
				case f.Pkg != object.file.Pkg:
					asks = true
					elsewhere = diag.Label{Span: f.Span, Text: "the package `" + program.Packages[f.Pkg].Name + "` declares it here"}
					held = false
				default:
					own = f
					held = held && asks
				}
			}
			if !asks && !held {
				// Only the package of the file declares it, and means this one.
				if s.form != forms[s.name] {
					diags = append(diags, files.differs(object.file, s, forms[s.name], own))
				}
				continue
			}
			d.Message = "the C file `" + object.file.Shown + "` defines `" + s.name + "`, which other code of the program calls as well"
			switch {
			case elsewhere.Text != "":
				d.Related = append(d.Related, elsewhere)
				d.Notes = []string{"the linker would give that package the function of this file without a word, whatever it means by the name: the functions of a C file belong to the package that it is compiled with"}
				d.Help = append(d.Help, "or, where the other package means this function, declare it in the package `"+program.Packages[object.file.Pkg].Name+"` alone, and call it through that")
			default:
				d.Notes = []string{"cb calls the `" + s.name + "` of the C library in every program, and the linker would give it this one without a word"}
			}
			diags = append(diags, files.located(object.file, s.name, d))
		}
	}
	diag.Sort(diags)
	return files.file, diags
}

// differs reports a function of C that the package of its file declares with other parameters or another
// result than it has there. form is what the program passes and expects.
func (p *pages) differs(f mir.CFile, s cSymbol, form string, declared mir.Func) diag.Diagnostic {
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
	case s.form == "":
		d.Message = "`" + s.name + "` is a variable of C, and declared here as a function"
		defined = "defined here as a variable"
		d.Notes = []string{"a call would run what lies in the variable"}
		d.Help = []string{"write a function of C that returns the variable or its address, and declare that one"}
	case strings.Contains(spoken(s.form), "struct"):
		d.Notes = append(d.Notes, "a struct that C takes or returns by value has no way yet from an `extern` declaration")
		d.Help = []string{"let the C function take and return a pointer to the struct"}
	}
	if span, found := p.definition(f, s.name); found {
		d.Related = append(d.Related, diag.Label{Span: span, Text: defined})
	} else {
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

// definition returns where a C file defines a name.
func (p *pages) definition(f mir.CFile, name string) (source.Span, bool) {
	part, read := p.page(f.Path, f.Shown)
	if !read {
		return source.Span{}, false
	}
	at, _, found := defines(part.Text, name)
	return source.Span{Start: part.Start + at, End: part.Start + at + len(name)}, found
}

// defines finds the definition of a name in the text of a C file, and reports whether it is `static`.
// It reads the text as a C compiler does before any macro is expanded: comments, texts and the lines of
// the preprocessor are passed over, and what stands in braces defines nothing for others. A definition
// that a macro writes is not found.
func defines(text string, name string) (at int, static bool, found bool) {
	braces, round := 0, 0
	here, declared := -1, -1
	isStatic, isExtern, called := false, false, false
	lineStart := true
	reset := func() { here, isStatic, isExtern, called = -1, false, false, false }
	for i := 0; i < len(text); {
		b := text[i]
		switch {
		case b == '\n':
			lineStart = true
			i++
			continue
		case b == ' ' || b == '\t' || b == '\r':
			i++
			continue
		case b == '#' && lineStart:
			for i < len(text) && text[i] != '\n' {
				if text[i] == '\\' && i+1 < len(text) {
					i++
				}
				i++
			}
			continue
		case strings.HasPrefix(text[i:], "//"):
			for i < len(text) && text[i] != '\n' {
				i++
			}
			continue
		case strings.HasPrefix(text[i:], "/*"):
			end := strings.Index(text[i+2:], "*/")
			if end < 0 {
				return 0, false, false
			}
			i += end + 4
			continue
		}
		lineStart = false
		switch {
		case b == '"' || b == '\'':
			i++
			for i < len(text) && text[i] != b && text[i] != '\n' {
				if text[i] == '\\' {
					i++
				}
				i++
			}
			i++
			continue
		case isWordByte(b):
			end := i
			for end < len(text) && isWordByte(text[end]) {
				end++
			}
			if braces == 0 && round == 0 {
				switch word := text[i:end]; word {
				case "static":
					isStatic = true
				case "extern":
					isExtern = true
				case name:
					here = i
				}
			}
			i = end
			continue
		case b == '(':
			called = called || here >= 0 && round == 0 && braces == 0
			round++
		case b == ')':
			round--
		case b == '{' || b == '=':
			if braces == 0 && round == 0 && here >= 0 {
				return here, isStatic, true
			}
			if b == '{' {
				braces++
			}
		case b == '}':
			braces--
			if braces == 0 {
				reset()
			}
		case b == ';' && braces == 0 && round == 0:
			if here >= 0 && !isExtern && !called {
				return here, isStatic, true
			}
			reset()
		}
		i++
	}
	if declared >= 0 {
		return declared, false, true
	}
	return 0, false, false
}
