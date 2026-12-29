package build

import (
	"strconv"
	"strings"

	"github.com/comeback-lang/comeback/internal/mir"
	"github.com/comeback-lang/comeback/internal/target"
	"github.com/comeback-lang/comeback/internal/types"
)

// Some functions of C can be called by C alone (see mir.ThroughC). For each of them cb writes a function in C that
// takes the addresses of the structs, reads them and makes the call:
//
//	typedef struct { int cb_f1; int cb_f2; } cb_t1;
//	cb_t1 cb_c1(int, int) __asm__("div");
//	void cb_passes_1(void *cb_r, int cb_p1, int cb_p2) {
//		cb_t1 cb_v = cb_c1(cb_p1, cb_p2);
//		__builtin_memcpy(cb_r, &cb_v, sizeof cb_v);
//	}
//
// A struct that a header declares goes by the name that it has there, since the header may say more of it than its
// fields. One that the program declares is written with the fields that it has.
//
// A function that takes structs of several headers needs a file that includes them all, in the order in which it names
// them, and no other function decides what stands there. Behind another header one of them may mean something else: a
// macro may put a field into a struct, or a guard leave a header out. So cb writes a function that is given such a struct, by
// itself and inside of another one, there and behind its own header alone. Both have to pass it in the same way, and clang
// has to describe the struct in the same way in both files, with all that is in it (see otherForms):
//
//	typedef struct item cb_s1;
//	typedef struct { float cb_f1; cb_s1 cb_f2; } cb_w1;
//	typedef char cb_a1[_Alignof(cb_s1)];
//	cb_s1 cb_form_1(cb_s1 cb_v, cb_w1 cb_w, cb_a1 *cb_a) { return cb_v; }
//
// Where cb calls a function that no header of the file declares, it needs the types of these headers, and nothing else
// of them. What they define is left out of such a file (see onlyRead), and a function that one of them keeps for itself
// is another one than the one that cb calls, also under the same name: so cb writes the name with labelled in front of it.

// It is the other way round where C calls a function of the program that takes or returns a struct (see
// mir.CalledThroughC). The function that C calls is the one in C, under the name that the program gives it for C, and it hands
// the addresses on:
//
//	cb_t1 cb_called_2(int, cb_t1) __asm__("cb:nearest");
//	void cb_border_2(void *, int, void *);
//	cb_t1 cb_called_2(int cb_p1, cb_t1 cb_p2) { cb_t1 cb_v; cb_border_2(&cb_v, cb_p1, &cb_p2); return cb_v; }

// labelled stands in front of the name of a function in the files that cb writes, where the name is one for the linker.
const labelled = "cb:"

// writtenFor stands behind each line of C that cb writes for a function of the program, with the number of that, plus
// one. The text that clang compiles does not have it, so an object is kept also where the number changes.
const writtenFor = " // for function "

// textInC is the text of one C file with such functions.
type textInC struct {
	headers []int32 // the packages of the headers that it includes, in their order
	reads   bool    // it has nothing of these headers but their types
	first   int32   // the first function for which it is written, plus one
	pkg     int32   // the package of that
	text    string
	names   map[string]string // the types that it has a name for
	// others says of each of these types, by its name there, when a struct of a header in it is another one than where
	// the header is read by itself. It has nothing where the file has one header.
	others map[string][]string
}

// aroundC writes the files.
type aroundC struct {
	program mir.Program
	on      target.Target
	files   []textInC
	count   int                // of the types that have a name
	types   string             // the declarations of types for the function that is written
	forms   map[types.Type]int // the structs of headers whose way to a function is compared, and their numbers
	now     int32              // the function that is written, plus one
}

// throughC returns the C files of a program, with the functions of C that the emitter calls in the place of those that
// only C can call.
func throughC(program mir.Program, on target.Target) []mir.CFile {
	w := aroundC{program: program, on: target.Or(on), files: []textInC{}, forms: map[types.Type]int{}}
	through := mir.ThroughC(program)
	for i, at := range through {
		w.around(i+1, at)
	}
	for i, at := range mir.CalledThroughC(program) {
		w.before(len(through)+i+1, at)
	}
	out := []mir.CFile{}
	placed := map[int]bool{}
	for _, f := range program.CFiles {
		at := -1
		for i, file := range w.files {
			if f.Text != "" && len(file.headers) == 1 && !file.reads && file.headers[0] == f.Pkg {
				at = i
			}
		}
		if at < 0 {
			out = append(out, f)
		} else if !placed[at] {
			placed[at] = true
			out = append(out, w.file(at))
		}
	}
	for i := range w.files {
		if !placed[i] {
			out = append(out, w.file(i))
		}
	}
	return out
}

// file returns the C file at a place: the headers, what cb has written for functions of the header that have their
// body there, and behind them the functions of this step.
func (w *aroundC) file(at int) mir.CFile {
	file := w.files[at]
	if len(file.headers) == 0 {
		return mir.CFile{Pkg: file.pkg, Name: "cb:calls.c", Shown: "cb:calls.c", Text: file.text, For: file.first}
	}
	f, text := w.program.Packages[file.headers[0]].FromC, ""
	for i, header := range file.headers {
		if i > 0 {
			text += "#pragma pack()\n" // the header before it may leave another way to place fields behind it
		}
		text += w.program.Packages[header].FromC.Text
	}
	f.For, f.Joins, f.Reads = file.first, len(file.headers) > 1, file.reads
	for _, has := range w.program.CFiles {
		if !f.Reads && has.Text != "" && has.Pkg == file.headers[0] {
			text = has.Text
		}
	}
	f.Text = text + file.text
	return f
}

// fileWith returns the place of the file that includes these headers and no other one, in this order. reads says that it
// needs their types alone.
func (w *aroundC) fileWith(headers []int32, reads bool) int {
	for i, file := range w.files {
		same := len(file.headers) == len(headers) && file.reads == reads
		for k := 0; same && k < len(headers); k++ {
			same = file.headers[k] == headers[k]
		}
		if same {
			return i
		}
	}
	w.files = append(w.files, textInC{headers: headers, reads: reads, first: w.now, pkg: w.program.Funcs[w.now-1].Pkg, names: map[string]string{}, others: map[string][]string{}})
	return len(w.files) - 1
}

// headersFor returns the packages of the headers that a file needs with the function around f.
func (w *aroundC) headersFor(f mir.Func) []int32 {
	headers := []int32{}
	if w.program.InHeader(f) != "" {
		headers = append(headers, f.Pkg)
		return headers
	}
	for _, list := range [][]int32{f.Params, f.Results} {
		for _, local := range list {
			headers = w.headersOf(f.Locals[local].Type, headers)
		}
	}
	return headers
}

func holds(list []int32, x int32) bool {
	for _, has := range list {
		if has == x {
			return true
		}
	}
	return false
}

// around writes the function with a number around one of the program.
func (w *aroundC) around(number int, function int32) {
	T, f := w.program.Types, w.program.Funcs[function]
	inHeader := w.program.InHeader(f)
	headers := w.headersFor(f)
	w.now, w.types = function+1, ""
	at := w.fileWith(headers, inHeader == "" && len(headers) > 0)
	named := func(t types.Type) string {
		if T.CStruct(t) {
			return w.named(at, t, inHeader != "", f.Pkg)
		}
		return scalarInC(T, t)
	}
	pointer := f.Extern == mir.ThroughPointer
	takes, declared, args := []string{}, []string{}, []string{}
	gives, returns, before, behind := "void", "void", "", ""
	if len(f.Results) == 1 {
		t := f.Locals[f.Results[0]].Type
		gives = named(t)
		if T.CStruct(t) {
			takes = append(takes, "void *cb_r")
			before, behind = gives+" cb_v = ", " __builtin_memcpy(cb_r, &cb_v, sizeof cb_v);"
		} else {
			returns = gives
			before = "return (" + gives + ")"
		}
	}
	for i, param := range f.Params {
		t := f.Locals[param].Type
		if pointer && i == 0 {
			takes = append(takes, "void *cb_c")
			continue
		}
		name, kind := "cb_p"+strconv.Itoa(i+1), named(t)
		if T.CStruct(t) {
			takes = append(takes, "void *"+name)
			args = append(args, "*("+kind+" *)"+name)
		} else {
			takes = append(takes, kind+" "+name)
			args = append(args, name)
		}
		if !f.BehindDots(i) {
			declared = append(declared, kind)
		}
	}
	if f.Dots > 0 {
		declared = append(declared, "...")
	}
	symbol := strconv.Itoa(number)
	called := "cb_c" + symbol
	text := ""
	switch {
	case inHeader != "":
		called = "(" + inHeader + ")"
	case pointer:
		called = "((" + gives + " (*)(" + listInC(declared) + "))cb_c)"
	default:
		mark := ""
		if w.on.System == "darwin" {
			mark = "_"
		}
		text = gives + " " + called + "(" + listInC(declared) + ") __asm__(\"" + labelled + mark + f.Extern + "\");\n"
	}
	text += returns + " cb_passes_" + symbol + "(" + listInC(takes) + ") { " + before + called + "(" + strings.Join(args, ", ") + ");" + behind + " }\n"
	if !pointer {
		text += "void *cb_address_" + symbol + "(void) { return (void *)" + called + "; }\n"
	}
	if len(headers) > 0 {
		w.types = typesInC(w.types)
		text = withoutMacros(inHeader, text)
	}
	w.files[at].text += w.lines(w.types + text)
}

// before writes the function with a number that C calls in the place of one of the program.
func (w *aroundC) before(number int, function int32) {
	T, f := w.program.Types, w.program.Funcs[function]
	headers := w.headersFor(f)
	w.now, w.types = function+1, ""
	at := w.fileWith(headers, len(headers) > 0)
	named := func(t types.Type) string {
		if T.CStruct(t) {
			return w.named(at, t, false, f.Pkg)
		}
		return scalarInC(T, t)
	}
	symbol := strconv.Itoa(number)
	gives, returns, hands := "void", "void", ""
	takes, passes, args := []string{}, []string{}, []string{}
	behind := ""
	if len(f.Results) == 1 {
		t := f.Locals[f.Results[0]].Type
		gives = named(t)
		if T.CStruct(t) {
			hands, behind = gives+" cb_v; ", " return cb_v;"
			passes, args = append(passes, "void *"), append(args, "&cb_v")
		} else {
			returns, hands = gives, "return "
		}
	}
	declared := []string{}
	for i, param := range f.TakenByC() {
		t := f.Locals[param].Type
		name, kind := "cb_p"+strconv.Itoa(i+1), named(t)
		takes, declared = append(takes, kind+" "+name), append(declared, kind)
		if T.CStruct(t) {
			passes, args = append(passes, "void *"), append(args, "&"+name)
		} else {
			passes, args = append(passes, kind), append(args, name)
		}
	}
	called := "cb_called_" + symbol
	text, inFile := "", "static "
	if f.Symbol != "" {
		mark := ""
		if w.on.System == "darwin" {
			mark = "_"
		}
		text, inFile = gives+" "+called+"("+listInC(declared)+") __asm__(\""+labelled+mark+f.Symbol+"\");\n", ""
	}
	text += returns + " cb_border_" + symbol + "(" + listInC(passes) + ");\n"
	text += inFile + gives + " " + called + "(" + listInC(takes) + ") { " + hands + "cb_border_" + symbol + "(" + strings.Join(args, ", ") + ");" + behind + " }\n"
	text += "void *cb_address_" + symbol + "(void) { return (void *)" + called + "; }\n"
	if len(headers) > 0 {
		w.types = typesInC(w.types)
		text = withoutMacros("", text)
	}
	w.files[at].text += w.lines(w.types + text)
}

// lines returns lines of C with what says for which function they are written.
func (w *aroundC) lines(text string) string {
	return strings.ReplaceAll(text, "\n", writtenFor+strconv.Itoa(int(w.now))+"\n")
}

// headersOf adds the headers of the structs in a type to a list, as the packages that they are.
func (w *aroundC) headersOf(t types.Type, list []int32) []int32 {
	T := w.program.Types
	for T.Under(t) == types.KindArray {
		t = T.Elem(t)
	}
	if !T.CStruct(t) {
		return list
	}
	if of := w.program.StructInHeader(t); of != types.Invalid {
		if !holds(list, T.Package(of)) {
			list = append(list, T.Package(of))
		}
		return list
	}
	under := T.Underlying(t)
	for i := range T.Count(under) {
		list = w.headersOf(T.Field(under, i).Type, list)
	}
	return list
}

// named returns the name of a struct in the file at a place, and declares it there the first time. A function of the
// header pkg has the names of that header: a header before it may have the same type.
func (w *aroundC) named(at int, t types.Type, ofFunction bool, pkg int32) string {
	T := w.program.Types
	spelled := mir.Spelled{}
	if of := w.program.StructInHeader(t); of != types.Invalid {
		t = of
		if !ofFunction {
			pkg = T.Package(t)
		}
		for _, s := range w.program.Packages[pkg].Spelled {
			if s.Name == T.Name(t) {
				spelled = s
			}
		}
		if spelled.C == "" {
			panic("build: a struct of a header without a name in C: " + T.String(t))
		}
	}
	key := strconv.Itoa(int(t))
	if spelled.C != "" {
		key = strconv.Itoa(int(pkg)) + "." + T.Name(t)
	}
	if name, known := w.files[at].names[key]; known {
		return name
	}
	text := spelled.C
	others := []string{}
	if text == "" {
		under := T.Underlying(t)
		for i := range T.Count(under) {
			of, behind := T.Field(under, i).Type, ""
			for T.Under(of) == types.KindArray {
				behind += "[" + strconv.FormatInt(T.Len(of), 10) + "]"
				of = T.Elem(of)
			}
			kind := ""
			if T.CStruct(of) {
				kind = w.named(at, of, false, pkg)
				for _, other := range w.files[at].others[kind] {
					if !strings.Contains(strings.Join(others, ""), other) {
						others = append(others, other)
					}
				}
			} else {
				kind = scalarInC(T, of)
			}
			text += " " + kind + " cb_f" + strconv.Itoa(i+1) + behind + ";"
		}
		text = "struct {" + text + " }"
	}
	w.count++
	name := "cb_t" + strconv.Itoa(w.count)
	w.types += "typedef " + text + " " + name + ";\n"
	size := strconv.FormatInt(T.Size(t, w.on.Layout), 10)
	if of := w.program.StructInHeader(t); len(w.files[at].headers) > 1 && of != types.Invalid {
		w.types += w.form(of, spelled.C)
		others = append(others, " || sizeof("+name+") != "+size+" || _Alignof("+name+") != "+strconv.FormatInt(T.Align(t, w.on.Layout), 10))
	} else {
		// comeback and C have to agree on its size: the one reads what the other wrote. Where a struct of a header in it
		// is another one, that is told of by itself (see otherForms).
		w.types += "_Static_assert(sizeof(" + name + ") == " + size + strings.Join(others, "") + ", \"" + spelled.C + "\");\n"
	}
	w.files[at].names[key], w.files[at].others[name] = name, others
	return name
}

// form returns the function that shows how a struct of a header is passed, by itself and in another struct. It has the
// same function made behind the header alone.
func (w *aroundC) form(of types.Type, spelled string) string {
	number, known := w.forms[of]
	written := func(number string) string {
		text := "_Static_assert(_Alignof(" + spelled + ") > 0, \"\");\n" // clang names the struct where it does not know what is in it
		text += "typedef " + spelled + " cb_s" + number + ";\n"
		text += "typedef struct { float cb_f1; cb_s" + number + " cb_f2; } cb_w" + number + ";\n"
		text += "typedef char cb_a" + number + "[_Alignof(cb_s" + number + ")];\n"
		return text + "cb_s" + number + " cb_form_" + number + "(cb_s" + number + " cb_v, cb_w" + number + " cb_w, cb_a" + number + " *cb_a) { return cb_v; }\n"
	}
	if !known {
		number = len(w.forms) + 1
		w.forms[of] = number
		alone := w.fileWith([]int32{w.program.Types.Package(of)}, true)
		size := "_Static_assert(sizeof(" + spelled + ") == " + strconv.FormatInt(w.program.Types.Size(of, w.on.Layout), 10) + ", \"" + spelled + "\");\n"
		w.files[alone].text += w.lines(typesInC(written(strconv.Itoa(number)) + size))
	}
	return written(strconv.Itoa(number))
}

// typesInC returns declarations of types as they stand behind a header, which may leave another way to place fields
// behind it, and macros.
func typesInC(declared string) string {
	if declared == "" {
		return ""
	}
	return withoutMacros("", "#pragma pack(push)\n#pragma pack()\n"+declared+"#pragma pack(pop)\n")
}

// withoutMacros returns lines of C in which each word means what C or the header declares by it, where the header has a
// macro of the same name as well. The words of but stay what the header makes of them.
func withoutMacros(but string, lines string) string {
	before, behind := "", ""
	seen := map[string]bool{"pragma": true, "pack": true, "push": true, "pop": true}
	for _, word := range wordsInC(but) {
		seen[word] = true
	}
	for _, word := range wordsInC(lines) {
		if seen[word] || word[0] >= '0' && word[0] <= '9' {
			continue
		}
		seen[word] = true
		before += "#pragma push_macro(\"" + word + "\")\n#undef " + word + "\n"
		behind += "#pragma pop_macro(\"" + word + "\")\n"
	}
	return before + lines + behind
}

// wordsInC returns the names, the keywords and the numbers in a text of C.
func wordsInC(text string) []string {
	return strings.FieldsFunc(text, func(r rune) bool { return r < 0x80 && !isWordByte(byte(r)) })
}

// listInC writes a list of parameters.
func listInC(params []string) string {
	if len(params) == 0 {
		return "void"
	}
	return strings.Join(params, ", ")
}

// scalarInC writes the type of a number or a pointer: one that crosses in the same way.
func scalarInC(T types.Table, t types.Type) string {
	if T.IsRaw(t) {
		return "void *"
	}
	switch T.Under(t) {
	case types.KindBool:
		return "_Bool"
	case types.KindFloat32:
		return "float"
	case types.KindFloat64:
		return "double"
	}
	kind := map[int]string{8: "char", 16: "short", 32: "int", 64: "long long"}[T.Bits(t)]
	if T.IsUnsigned(t) {
		return "unsigned " + kind
	}
	return "signed " + kind
}
