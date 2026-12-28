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
	// empty for a variable, and unknownForm for a function whose form its file does not say.
	form string
	// way has the words that say how a function is called, where that is not the way of C: `win64cc`.
	way string
}

// unknownForm stands for the form of a function that is chosen when the program starts.
const unknownForm = "?"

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
	functions, others := map[string]cSymbol{}, map[string]string{} // by name, and the second names of functions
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
			functions[s.name] = s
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
				if target, chosen := secondName(rest); chosen {
					read.symbols[len(read.symbols)-1].form = unknownForm
				} else if target != "" {
					others[name] = target
				}
			}
		case 'm':
			read.assembly = read.assembly || strings.HasPrefix(line, "module asm ")
		case ' ':
			read.assembly = read.assembly || strings.Contains(line, " asm ") && callsAssembly(line)
		case '!':
			read.options = read.options || strings.HasPrefix(line, "!llvm.dependent-libraries = !{!") || strings.HasPrefix(line, "!llvm.linker.options = !{!")
		}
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

// secondName returns the name that a line gives another name to, and reports whether the program chooses
// the function as it starts: `alias i32 (i32), ptr @f`, `ifunc i32 (i32), ptr @choose`.
func secondName(rest string) (string, bool) {
	for rest != "" {
		word, behind, _ := strings.Cut(rest, " ")
		switch word {
		case "ifunc":
			return "", true
		case "alias":
			at := strings.LastIndexByte(behind, '@')
			name, _ := irName(behind[max(at, 0):])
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
		takes = append(takes, irType(part))
		for _, word := range wordsOf(part) {
			switch word {
			case "swiftself", "swifterror", "swiftasync", "inreg", "nest", "preallocated":
				ways = append(ways, word)
			}
		}
	}
	gives := irType(before)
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

// listed writes the names that a C file defines, and those that it takes from the system, as a text that
// is kept with its object, and unlisted reads it.
func listed(symbols []cSymbol, taken []string) string {
	var b strings.Builder
	for _, s := range symbols {
		b.WriteString(s.name + "\t" + s.form + "\t" + s.way + "\n")
	}
	for _, name := range taken {
		b.WriteString(name + "\n")
	}
	return b.String()
}

func unlisted(text string) ([]cSymbol, []string) {
	symbols, taken := []cSymbol{}, []string{}
	for _, line := range strings.Split(text, "\n") {
		if parts := strings.Split(line, "\t"); len(parts) == 3 {
			symbols = append(symbols, cSymbol{name: parts[0], form: parts[1], way: parts[2]})
		} else if line != "" {
			taken = append(taken, line)
		}
	}
	return symbols, taken
}

// takenFrom returns the names among those that a C file uses which a header of the system declares. text
// is the file with its includes expanded, where a line such as `# 12 "/usr/include/stdlib.h" 1 3 4` says
// from which file the next one is, and with a 3 that it is the system's.
func takenFrom(text string, uses []cSymbol) []string {
	asked, functions := map[string]bool{}, map[string]bool{}
	for _, s := range uses {
		asked[s.name] = true
		functions[s.name] = s.form != ""
	}
	taken := []string{}
	system := false
	for at := 0; at < len(text); {
		end := strings.IndexByte(text[at:], '\n')
		if end < 0 {
			end = len(text) - at
		}
		line := text[at : at+end]
		at += end + 1
		if strings.HasPrefix(line, "# ") {
			flags := strings.Fields(line[strings.LastIndexByte(line, '"')+1:])
			system = false
			for _, flag := range flags {
				system = system || flag == "3"
			}
			continue
		}
		if !system {
			continue
		}
		for i := 0; i < len(line); i++ {
			if !isWordByte(line[i]) {
				continue
			}
			start := i
			for i < len(line) && isWordByte(line[i]) {
				i++
			}
			name := line[start:i]
			if !asked[name] {
				continue
			}
			behind := strings.TrimLeft(line[i:], " ")
			// A function is declared with a bracket behind its name, a variable without.
			if functions[name] == strings.HasPrefix(behind, "(") {
				taken = append(taken, name)
				asked[name] = false
			}
		}
	}
	return taken
}

// ofSystem says why no C file of a program may define a name that every program has from its system, or
// returns nothing for another name. The linker takes the definition of the C file for all of them, and
// says a word about it only where the other stands in an object file.
func ofSystem(name string) string {
	switch name {
	case "malloc", "calloc", "realloc", "free", "cfree", "aligned_alloc", "posix_memalign", "memalign", "valloc", "pvalloc", "reallocarray", "malloc_usable_size", "free_sized", "free_aligned_sized":
		return "the memory of the whole program comes and goes through the functions around `malloc`: that of its comeback code, of the C library and of every other library, and the linker would give them all this one without a word"
	case "_start", "__start", "_init", "_fini", "_edata", "_end", "__bss_start", "__data_start", "data_start", "_IO_stdin_used", "__dso_handle", "__TMC_END__", "_DYNAMIC", "_GLOBAL_OFFSET_TABLE_", "__gmon_start__", "__ehdr_start", "__executable_start":
		return "the C library and the linker bring `" + name + "` with them: a program is started, ended and laid out with it"
	}
	for _, start := range []string{"__libc_", "__init_array_", "__fini_array_", "__preinit_array_", "__cxa_", "__stack_chk_", "__tls_", "__pthread_"} {
		if strings.HasPrefix(name, start) {
			return "the C library brings `" + name + "` with it, and runs every program with its own"
		}
	}
	for _, start := range []string{"_Unwind_", "_dl_", "dl_iterate_phdr", "__register_frame", "__deregister_frame", "__gcc_personality_", "__gxx_personality_"} {
		if strings.HasPrefix(name, start) {
			return "the system finds its way through the stack with `" + name + "`, and every panic of the program goes that way"
		}
	}
	return ""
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
	defined, used, calls := map[string]bool{}, map[string]bool{}, map[string]cSymbol{}
	for _, s := range own.symbols {
		defined[s.name] = true
	}
	for _, s := range own.uses {
		used[s.name] = true
		calls[s.name] = s
	}
	always := map[string]bool{}
	for _, name := range unasked {
		used[name], always[name] = true, true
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
				d.Notes = []string{"what a C file defines without `static` has one name for the whole program, and one meaning: of two the linker refuses the second, or takes one and leaves the other out without a word"}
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
			if why := ofSystem(s.name); why != "" {
				d.Message = "the C file `" + object.file.Shown + "` defines `" + s.name + "`, which belongs to the system"
				d.Notes = []string{why}
				diags = append(diags, files.located(object.file, s.name, d))
				continue
			}
			if !used[s.name] {
				if other, takes := takenElsewhere(made, i, s.name); takes {
					d.Message = "the C file `" + object.file.Shown + "` defines `" + s.name + "`, and `" + other.Shown + "`, of the package `" + program.Packages[other.Pkg].Name + "`, means the one of the system"
					d.Notes = []string{"`" + other.Shown + "` has the declaration from a header outside of the program, and the linker would give it this one without a word: what a C file defines without `static` has one name for the whole program"}
					if span, found := files.call(other, s.name); found {
						d.Related = append(d.Related, diag.Label{Span: span, Text: "this means the one of the system"})
					}
					d.Help = append(d.Help, "or, where the other file means this one, let it include a header of the package `"+program.Packages[object.file.Pkg].Name+"` that declares it")
					diags = append(diags, files.located(object.file, s.name, d))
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
				case f.Pkg != object.file.Pkg:
					asks = true
					elsewhere = diag.Label{Span: f.Span, Text: "the package `" + program.Packages[f.Pkg].Name + "` declares it here"}
					held = false
				default:
					own = f
					held = held && asks
				}
			}
			if !asks && !held && !always[s.name] {
				// Only the package of the file declares it, and means this one.
				if called := calls[s.name]; s.form != unknownForm && (s.form != called.form || s.way != called.way) {
					diags = append(diags, files.differs(object.file, s, called.form, own))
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
				d.Notes = []string{"cb may call the `" + s.name + "` of the C library in any program, and the linker would give it this one without a word"}
			}
			diags = append(diags, files.located(object.file, s.name, d))
		}
	}
	diag.Sort(diags)
	return files.file, diags
}

// takenElsewhere returns the C file of another package that takes a name from the system, where the C file
// at an index of those that were made defines it.
func takenElsewhere(made []cObject, at int, name string) (mir.CFile, bool) {
	for _, object := range made {
		if object.file.Pkg == made[at].file.Pkg {
			continue
		}
		for _, taken := range object.taken {
			if taken == name {
				return object.file, true
			}
		}
	}
	return mir.CFile{}, false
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
	case s.form != "" && s.way != "":
		d.Message = "the C function `" + s.name + "` is not called in the way of C"
		d.Primary.Text = "declared here, and called as every function of C"
		defined = "defined here with another way to pass its values, `" + s.way + "`"
		d.Notes = []string{"both sides of a call have to agree in which registers the values lie, and an `extern` function is called as C calls a function that says nothing about it"}
		d.Help = []string{"take the attribute that says so away from `" + s.name + "`, such as `ms_abi` or `vectorcall`", "or write a function of C without it, which calls this one, and declare that"}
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

// definition returns where a C file defines a name.
func (p *pages) definition(f mir.CFile, name string) (source.Span, bool) {
	part, read := p.page(f.Path, f.Shown)
	if !read {
		return source.Span{}, false
	}
	at, _, found := defines(part.Text, name)
	return source.Span{Start: part.Start + at, End: part.Start + at + len(name)}, found
}
