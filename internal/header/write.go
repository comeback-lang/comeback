package header

import (
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/comeback-lang/comeback/internal/syntax"
)

// Made is what a program gets of a header.
type Made struct {
	Types   []Declared // the types that the file declares, but for second names of others
	Rest    []string   // its other declarations
	Refused []Refusal  // the names that a program cannot use, and why
	Opaque  []Reason   // the types that stand behind a raw pointer only
	Partial []Reason   // the types of which C knows more than the declaration shows, so that no two values are compared
	Renamed []Renamed  // the names that the file declares under another one
	Layouts []Layout   // where C has the fields of the structs
	C       string     // functions of C around those that have their body in the header
	Include string     // the lines with which a C file takes the header in
	Packed  []string   // the types for a value at any address, each of which has the methods `Get` and `Set`
	Spelled []Spelled  // how C writes each struct and each union that the file declares with fields
	Through []Spelled  // the functions that only C can call, by the name that the file gives the linker
	Given   []string   // the functions among Rest that the program does not take: it has a function of its own for each
	Never   []string   // what the header says never returns, `_Noreturn`, among the names that functions of the program have for C
	Ends    []string   // the functions among Rest of which it says the same, by their symbols
	Scan    Scan       // what else is in the header
	ofC     string     // the name of package `c` in the file, and that of `unsafe`
	raw     string
}

// Declared is a type that the file declares: a struct, a union or an enum of C.
type Declared struct {
	Name string
	Text string
}

// Refusal says why a program cannot use a name of a header. A field is written behind its struct:
// `struct_tm.x`.
type Refusal struct {
	Name    string
	Message string // `X` is a variable of C ..., without the place
	Label   string // what is said below the name
	Notes   []string
	Help    []string
	ForC    string // the name in C, where a function of the program has it, which cannot be compared for this reason
}

// Reason says why something does not hold for a type.
type Reason struct {
	Name  string
	Why   string
	Loose bool // a pointer to one is an `unsafe.Pointer` in the functions and the structs of the header
}

// Renamed is a name that means something else in the file with the declarations, so that it stands there
// under another one: a header may call its type of 32 bits `int32`.
type Renamed struct {
	Name string
	To   string
}

// Layout says how large a struct is in C, and where its fields are, in bytes.
type Layout struct {
	Name   string
	Size   int64
	Align  int64
	Fields []Field
	Whole  string // all that C has in it
}

// Spelled says how C writes something that the file declares.
type Spelled struct {
	Name string
	C    string
	Of   string // the name of a function in the file, where Name is its symbol
}

// Field is a field of a struct of C, by the name that a program writes.
type Field struct {
	Name string
	At   int64
}

// mostAligned is the largest number of bytes that comeback places a value at a multiple of.
const mostAligned = 8

// writer makes the declarations out of the facts.
type writer struct {
	facts   facts
	scan    Scan
	label   string          // begins the names of the functions of C that cb writes
	called  map[int]string  // the name of a struct, a union or an enum, by its node
	named   map[string]int  // the type that the file declares for a name that the program asks for
	wanted  map[int]string  // the name that the program has for one
	used    map[string]bool // the names that the file declares or is asked for
	asked   map[int]int64   // of how many bytes the place of a struct or a union is a multiple in C
	whole   []int           // those with fields that the file declares
	aligned map[string]int64
	opaque  map[string]bool
	handles map[string]string // what the file calls each typedef for `void` that has a type of its own, see handle
	asksFor map[string]string // what the program calls each name of C that it takes
	packs   map[string]string // the type for a value at any address, by the text of the type of the value, see anywhere
	partial map[string]bool
	own     map[int]int64 // the same for the type itself, where a typedef that names it asks for another place
	least   map[int]int64 // see lent
	counted bool          // whether least was filled
	pointer int64         // the size of a pointer, in bits
	ofC     string
	raw     string
	written map[int]string         // see namesInC
	looked  bool                   // whether written was filled
	taken   map[string]string      // the functions that the file declares, by their names for the linker
	fielded map[string][][2]string // the fields of each struct, by its name: each as a program writes it, and as C does
	made    Made
}

// Write makes the declarations of the names that a program takes from a header. ir is what clang made of
// the asking file without the lines that it refused, and label a word that no other header of the program
// has.
func Write(names []Name, ir string, refused map[int]bool, s Scan, label string) Made {
	return write(names, ir, refused, s, label).made
}

func write(names []Name, ir string, refused map[int]bool, s Scan, label string) writer {
	w := writer{facts: readFacts(ir), scan: s, label: label, called: map[int]string{}, named: map[string]int{}, wanted: map[int]string{}, used: map[string]bool{}, asked: map[int]int64{}, whole: []int{},
		aligned: map[string]int64{}, opaque: map[string]bool{}, handles: map[string]string{}, asksFor: map[string]string{}, packs: map[string]string{}, fielded: map[string][][2]string{}, partial: map[string]bool{}, own: map[int]int64{}, taken: map[string]string{}, ofC: "c", raw: "unsafe"}
	w.made = Made{Types: []Declared{}, Rest: []string{}, Refused: []Refusal{}, Opaque: []Reason{}, Partial: []Reason{}, Renamed: []Renamed{}, Layouts: []Layout{}, Packed: []string{}, Spelled: []Spelled{}, Through: []Spelled{}, Given: []string{}, Scan: s}
	for _, n := range w.facts.nodes {
		if n.fields["tag"] == "DW_TAG_pointer_type" {
			w.pointer = max(w.pointer, n.bits("size"))
		}
	}
	w.answers()
	for i, n := range names {
		w.used[n.Written] = true
		if !n.Tag && w.asksFor[n.C] == "" {
			w.asksFor[n.C] = n.Written
		}
		if refused[lineOf(i, asType)] || n.Written == "_" || n.Given {
			continue
		}
		// The type itself, or the one that has no other name than this one.
		id := w.plain(w.typeBehind(ours+"y"+strconv.Itoa(i)), false)
		if at := w.facts.at(id); !n.Tag && at.fields["tag"] == "DW_TAG_typedef" {
			if id = w.plain(at.ref("baseType"), false); w.facts.at(id).fields["name"] != "" {
				continue
			}
		}
		own := w.asked[id]
		if w.facts.at(id).fields["tag"] == "DW_TAG_enumeration_type" {
			own = max(w.facts.at(id).bits("align")/8, w.ours(id))
		}
		if own > 0 && w.placed(w.typeBehind(ours+"y"+strconv.Itoa(i))) > own {
			// It asks for another place than the type has, and is one of its own (see typeNamed).
			continue
		}
		if tag := w.facts.at(id).fields["tag"]; w.facts.at(id).kind == "DICompositeType" && tag != "DW_TAG_array_type" && w.wanted[id] == "" {
			w.wanted[id] = n.Written
		}
	}
	w.ofC, w.raw = w.unused("c"), w.unused("unsafe")
	// The types come first, so that each has the name that the program asks for.
	for i, n := range names {
		if n.Given {
			continue
		}
		if n.Written == "_" {
			if _, isMacro := s.macros["_"]; !isMacro && refused[lineOf(i, asType)] && refused[lineOf(i, asPlace)] && refused[lineOf(i, asValue)] {
				continue // the header has nothing of this name
			}
			w.refuse(Refusal{
				Name:    "_",
				Message: "what C calls `_` has no name in comeback",
				Label:   "`_` stands here for what nothing refers to",
				Help:    []string{"write another name for it in C, in a header of the package that includes this one"},
			})
		} else if !refused[lineOf(i, asType)] {
			if m, isMacro := s.macros[n.C]; isMacro && !n.Tag && w.aboutGlobal(ours+"y"+strconv.Itoa(i)) == none {
				w.noConstant(n, m) // `#define API extern int` says how something is declared as well
				continue
			}
			w.typeNamed(n, w.typeBehind(ours+"y"+strconv.Itoa(i)))
		}
	}
	for id := range w.facts.nodes {
		name := w.wanted[id]
		if _, known := w.named[name]; name != "" && w.called[id] != "" && !known {
			w.named[name] = id
		}
	}
	for i, n := range names {
		if n.Given {
			w.given(n, i, refused)
		} else if refused[lineOf(i, asType)] && n.Written != "_" {
			w.value(n, i, refused)
		}
	}
	w.made.ofC, w.made.raw = w.ofC, w.raw
	return w
}

// spelled returns how C writes a struct or a union, and nothing for one that has no name outside of a function.
func (w *writer) spelled(id int) string {
	if !w.looked {
		w.looked, w.written = true, w.namesInC()
	}
	return w.written[id]
}

// Taken is a header of the program that stands before another one, and has some of the types of that:
// each is then the type of the header before, so that a value of it goes from one package to the other.
type Taken struct {
	Path  string // its import path
	Types []string
}

// Shared returns the types that two headers have in common: those that both declare with the same text and the
// same layout, where all that they name is the same too.
func Shared(before Made, m Made) []string {
	texts, others := before.said(), m.said()
	declares, same := map[string]bool{}, map[string]bool{}
	for _, d := range m.Types {
		declares[d.Name] = true
		if text, both := texts[d.Name]; both && text == others[d.Name] && before.ofC == m.ofC && before.raw == m.raw {
			same[d.Name] = true
		}
	}
	for again := true; again; {
		again = false
		for _, d := range m.Types {
			if !same[d.Name] {
				continue
			}
			for _, word := range wordsOf(d.Text) {
				if declares[word] && !same[word] {
					delete(same, d.Name)
					again = true
					break
				}
			}
		}
	}
	names := []string{}
	for _, d := range m.Types {
		if same[d.Name] {
			names = append(names, d.Name)
		}
	}
	return names
}

// said returns all that is known of each type of a header, as one text.
func (m Made) said() map[string]string {
	about := map[string]string{}
	for _, d := range m.Types {
		about[d.Name] = d.Text
	}
	for _, l := range m.Layouts {
		about[l.Name] += "size " + strconv.FormatInt(l.Size, 10) + " align " + strconv.FormatInt(l.Align, 10)
		for _, f := range l.Fields {
			about[l.Name] += " " + f.Name + " " + strconv.FormatInt(f.At, 10)
		}
		about[l.Name] += " " + l.Whole
	}
	for _, o := range m.Opaque {
		about[o.Name] += " opaque: " + o.Why
	}
	for _, p := range m.Partial {
		about[p.Name] += " partial: " + p.Why
	}
	return about
}

// wordsOf returns the words of a declaration.
func wordsOf(text string) []string {
	words := []string{}
	start := -1
	for i := 0; i <= len(text); i++ {
		if i < len(text) && isWord(text[i]) {
			if start < 0 {
				start = i
			}
			continue
		}
		if start >= 0 {
			words = append(words, text[start:i])
		}
		start = -1
	}
	return words
}

// Text returns a file of comeback with the declarations, in a package of that name. No type is in more than
// one element of taken.
func (m Made) Text(pkg string, taken []Taken) string {
	from, imports := map[string]string{}, []string{}
	used := map[string]bool{}
	for _, d := range m.Types {
		used[d.Name] = true
	}
	for _, text := range m.Rest {
		for _, word := range wordsOf(text) {
			used[word] = true
		}
	}
	for i, t := range taken {
		if len(t.Types) == 0 {
			continue
		}
		name := "h" + strconv.Itoa(i+1)
		for used[name] {
			name += "_"
		}
		for _, known := range t.Types {
			from[known] = name
		}
		imports = append(imports, "\nimport "+name+" "+strconv.Quote(t.Path)+"\n")
	}
	declarations := []string{}
	for _, d := range m.Types {
		if name, is := from[d.Name]; is {
			declarations = append(declarations, "type "+d.Name+" = "+name+"."+d.Name+"\n")
		} else {
			declarations = append(declarations, d.Text)
		}
	}
	declarations = append(declarations, m.Rest...)
	var b strings.Builder
	b.WriteString("package " + pkg + "\n")
	for _, imported := range [][2]string{{m.ofC, "c"}, {m.raw, "unsafe"}} {
		if !names(declarations, imported[0]) {
			continue
		}
		name := ""
		if imported[0] != imported[1] {
			name = imported[0] + " "
		}
		b.WriteString("\nimport " + name + strconv.Quote(imported[1]) + "\n")
	}
	for _, text := range imports {
		b.WriteString(text)
	}
	for _, text := range declarations {
		b.WriteString("\n" + text)
	}
	return b.String()
}

// names reports whether a declaration names a package. The value of a constant names none: a text may look like it.
func names(declarations []string, pkg string) bool {
	for _, text := range declarations {
		if strings.HasPrefix(text, "const ") {
			text, _, _ = strings.Cut(text, " = ")
		}
		for from := 0; ; {
			at := strings.Index(text[from:], pkg+".")
			if at < 0 {
				break
			}
			at += from
			if at == 0 || !isWord(text[at-1]) {
				return true
			}
			from = at + 1
		}
	}
	return false
}

// unused returns a name, with a `_` or more at its end where the file has it already, and keeps it.
func (w *writer) unused(name string) string {
	for w.used[name] {
		name += "_"
	}
	w.used[name] = true
	return name
}

// declare returns the name under which the file declares one that the program asks for.
func (w *writer) declare(name string) string {
	if !isOurs(name) {
		return name
	}
	to := w.unused(name + "_of_c")
	w.made.Renamed = append(w.made.Renamed, Renamed{Name: name, To: to})
	return to
}

// shown returns the name that a program writes for one that the file declares.
func (w *writer) shown(name string) string {
	for _, r := range w.made.Renamed {
		if r.To == name {
			return r.Name
		}
	}
	return name
}

// inLetters returns a name of C without the signs that no name of comeback has, such as the `$` of `sys$handle`, and
// nothing for one that has only these.
func inLetters(name string) string {
	name = strings.Join(strings.FieldsFunc(name, isNoLetter), "_")
	if name != "" && !isName(name) {
		name = "_" + name // a digit of another script stands at the start, or it is `_`
	}
	if isOurs(name) || isKeyword(name) {
		name += "_of_c" // without the sign, `uint8$` is the name of another type
	}
	return name
}

// isOurs reports whether a name means something else in the file with the declarations.
func isOurs(name string) bool {
	switch name {
	case "main", "init", "bool", "int8", "int16", "int32", "int64", "uint8", "uint16", "uint32", "uint64":
		return true
	}
	return false
}

func (w *writer) refuse(r Refusal) {
	w.made.Refused = append(w.made.Refused, r)
}

// aboutGlobal returns the node of the type of a variable of the asking file.
func (w *writer) aboutGlobal(name string) int {
	global, declared := w.facts.globals[name]
	expression := w.facts.at(global.about)
	if declared && expression.kind == "DIGlobalVariableExpression" {
		return w.facts.at(expression.ref("var")).ref("type")
	}
	return none
}

// typeBehind returns the type that a pointer of the asking file points to.
func (w *writer) typeBehind(name string) int {
	return w.facts.at(w.aboutGlobal(name)).ref("baseType")
}

// ---- Types

// plain returns the node behind the words `const` and `restrict`, which are no part of a type in comeback,
// and behind the typedefs when those are asked for too.
func (w *writer) plain(id int, typedefs bool) int {
	for {
		n := w.facts.at(id)
		switch tag := n.fields["tag"]; {
		case tag == "DW_TAG_const_type" || tag == "DW_TAG_restrict_type" || typedefs && tag == "DW_TAG_typedef":
			id = n.ref("baseType")
		default:
			return id
		}
	}
}

// fixed has the types of comeback for the names of `stdint.h` and `stddef.h`, and whether each has a sign.
var fixed = map[string]string{
	"int8_t": "int8", "int16_t": "int16", "int32_t": "int32", "int64_t": "int64",
	"uint8_t": "uint8", "uint16_t": "uint16", "uint32_t": "uint32", "uint64_t": "uint64",
	"size_t": "c.size_t", "ssize_t": "c.ssize_t", "ptrdiff_t": "c.ptrdiff_t", "intptr_t": "c.intptr_t", "uintptr_t": "c.uintptr_t",
}

// ofName returns the type of comeback for a typedef of C that has one, such as `int32_t`. A header may call
// something else so, which is told by its size and its sign.
func (w *writer) ofName(n node) string {
	name := n.fields["name"]
	to, known := fixed[name]
	basic := w.facts.at(w.plain(n.ref("baseType"), true))
	if !known || basic.kind != "DIBasicType" {
		return ""
	}
	signed := strings.HasPrefix(basic.fields["encoding"], "DW_ATE_signed")
	if !signed && !strings.HasPrefix(basic.fields["encoding"], "DW_ATE_unsigned") {
		return "" // it is no whole number
	}
	if signed == (strings.HasPrefix(name, "u") || name == "size_t") {
		return ""
	}
	if digits := strings.Trim(name, "uint_"); digits != "" && digits[0] >= '0' && digits[0] <= '9' && strconv.FormatInt(basic.bits("size"), 10) != digits {
		return ""
	}
	if rest, ofC := strings.CutPrefix(to, "c."); ofC {
		if basic.bits("size") != w.pointer {
			return "" // each of these is as wide as a pointer
		}
		return w.ofC + "." + rest
	}
	return to
}

// typeOf returns a type as comeback writes it, or else what it is that comeback has no type for, in the
// words of C. owner names a struct that has no name of its own.
func (w *writer) typeOf(id int, owner string) (string, string) {
	id = w.plain(id, false)
	if id == null {
		return "", "void"
	}
	n := w.facts.at(id)
	switch n.kind {
	case "DIBasicType":
		return w.basic(n)
	case "DISubroutineType":
		return "", "function type"
	case "DICompositeType":
		return w.composite(id, n, owner)
	case "DIDerivedType":
	default:
		return "", "type that clang does not describe"
	}
	switch n.fields["tag"] {
	case "DW_TAG_typedef":
		name := n.fields["name"]
		if strings.HasSuffix(name, "va_list") {
			return "", "va_list"
		}
		if to := w.ofName(n); to != "" {
			return to, ""
		}
		if w.plain(n.ref("baseType"), false) == null && !strings.Contains(strings.ToLower(name), "void") {
			return w.handle(name), ""
		}
		if under := w.facts.at(w.plain(n.ref("baseType"), false)); under.kind == "DICompositeType" && under.fields["name"] == "" && under.fields["tag"] != "DW_TAG_array_type" {
			// It has no other name.
			owner = Writable(name)
		}
		return w.typeOf(n.ref("baseType"), owner)
	case "DW_TAG_pointer_type":
		return w.pointerTo(n.ref("baseType"), owner)
	case "DW_TAG_volatile_type":
		return "", "volatile"
	case "DW_TAG_atomic_type":
		return "", "_Atomic"
	}
	return "", "type that comeback does not have"
}

// handle returns the type for a typedef such as `typedef void CURL;`, by which a header names something that it says
// nothing of: it stands behind a raw pointer only, and a pointer to one is no pointer to another. A typedef that has
// `void` in its own name, as `GLvoid`, means just that.
func (w *writer) handle(name string) string {
	if known, is := w.handles[name]; is {
		return known
	}
	to := Writable(name)
	if asked := w.asksFor[name]; asked != "" {
		to = w.declare(asked)
	} else {
		if !isName(to) || isOurs(to) {
			to = inLetters(name)
		}
		if to == "" {
			to = "_void" // of signs alone
		}
		to = w.unused(to)
	}
	w.handles[name] = to
	w.hide(to, "C has it as another name for `void`, and does not say what is in it")
	w.made.Types = append(w.made.Types, Declared{Name: to, Text: "type " + to + " struct{}\n"})
	return to
}

func (w *writer) basic(n node) (string, string) {
	names := map[string]string{
		"char": "char", "signed char": "schar", "unsigned char": "uchar", "short": "short", "unsigned short": "ushort", "int": "int", "unsigned int": "uint",
		"long": "long", "unsigned long": "ulong", "long long": "longlong", "unsigned long long": "ulonglong", "float": "float", "double": "double",
	}
	name := n.fields["name"]
	if name == "_Bool" {
		return "bool", ""
	}
	if to, known := names[name]; known {
		return w.ofC + "." + to, ""
	}
	if name == "complex" {
		name = "_Complex number"
	}
	return "", name
}

// pointerTo returns the type of a pointer to a type. Where comeback has no name for what it points to, it is
// a pointer to anything.
func (w *writer) pointerTo(to int, owner string) (string, string) {
	anything := w.raw + ".Pointer"
	under := w.plain(to, true)
	n := w.facts.at(under)
	switch {
	case under == null:
		if text, why := w.typeOf(to, owner); why == "" {
			return w.raw + ".Ptr[" + text + "]", ""
		}
		return anything, ""
	case n.kind == "DISubroutineType":
		sig := w.signature(under, owner)
		if sig.why != "" {
			return anything, ""
		}
		return w.ofC + ".Func[func(" + sig.params() + ")" + sig.result() + "]", ""
	case n.kind == "DICompositeType" && n.fields["name"] == "__va_list_tag":
		return "", "va_list"
	}
	text, why := w.typeOf(to, owner)
	for w.facts.at(under).fields["tag"] == "DW_TAG_array_type" {
		under = w.plain(w.facts.at(under).ref("baseType"), true) // an array lies where its elements do
	}
	if asked := w.placed(to); why != "" || asked > 0 && asked != w.placeInC(to) || asked == 0 && w.lent(under) {
		// What lies there has no type in comeback, or may stand where comeback reads no such value, or C asks
		// for a place where comeback does not put one.
		return anything, ""
	}
	return w.raw + ".Ptr[" + text + "]", ""
}

// lent reports whether a struct, a union or an enum has the place that comeback knows from a typedef alone: it has no
// name of its own, and each typedef that names it asks for a place, as in
// `typedef struct { int a, b; } pair __attribute__((aligned(8))), *at;`. What an `at` points to is one without that
// promise, unless it has such a place by itself.
func (w *writer) lent(id int) bool {
	n := w.facts.at(id)
	own := w.own[id]
	if n.fields["tag"] == "DW_TAG_enumeration_type" {
		own = max(n.bits("align")/8, w.ours(id))
	} else if kindOf(n) == "" {
		return false
	}
	return n.fields["name"] == "" && w.leastOf(id) > 0 && own != w.leastOf(id)
}

// leastOf returns the place that a typedef asks for which names a type, of several the one that asks for least.
func (w *writer) leastOf(id int) int64 {
	if !w.counted {
		w.counted, w.least = true, map[int]int64{}
		for typedef, t := range w.facts.nodes {
			if t.fields["tag"] != "DW_TAG_typedef" || w.facts.inFunction(t) {
				continue
			}
			under, asked := w.plain(typedef, true), w.placed(typedef)
			if known, is := w.least[under]; !is || asked < known {
				w.least[under] = asked
			}
		}
	}
	return w.least[id]
}

// signature is what a function takes and gives back, in the types of comeback.
type signature struct {
	takes []string
	gives string // empty where it returns nothing
	any   bool   // more arguments follow, `...`
	why   string // what comeback has no way for, in the words of C
	value bool   // a struct or a union crosses by value
	whole string // the type that why is about, which stands behind a raw pointer only
}

// params returns the parameters of a type of a function.
func (s signature) params() string {
	list := []string{}
	list = append(list, s.takes...)
	if s.any {
		list = append(list, "...")
	}
	return strings.Join(list, ", ")
}

// otherWay is why a function cannot be called that is not called as C calls one, such as one with `ms_abi`.
const otherWay = "another way to call"

// notSaid is why a function cannot be called whose parameters the header leaves out, as in `int f();`.
const notSaid = "parameters that the header does not give"

func (s signature) result() string {
	if s.gives == "" {
		return ""
	}
	return " " + s.gives
}

func (w *writer) signature(id int, owner string) signature {
	n := w.facts.at(id)
	sig := signature{takes: []string{}}
	parts := w.facts.at(n.ref("types")).parts
	if way := n.fields["cc"]; way != "" && way != "DW_CC_normal" {
		sig.why = otherWay
	}
	for i, part := range parts {
		if part == null {
			if i > 1 {
				sig.any = true
			} else if i == 1 {
				sig.why = notSaid
			}
			continue
		}
		if i == 0 && w.plain(part, true) == null {
			continue // `typedef void GLvoid; GLvoid clear(void);`
		}
		if at := w.facts.at(w.plain(part, false)); at.fields["tag"] == "DW_TAG_volatile_type" {
			part = at.ref("baseType") // a value crosses as any other: the function may keep it so
		}
		text, why := w.typeOf(part, owner)
		if under := w.plain(part, true); why == "" && w.opaque[text] {
			why = "`" + w.shown(text) + "` by value"
			if sig.why == "" {
				sig.whole = text
			}
		} else if why == "" && kindOf(w.facts.at(under)) != "" {
			sig.value = true
			if w.spelled(under) == "" {
				why = "struct without a name"
			}
		}
		if sig.why == "" {
			sig.why = why
		}
		if i == 0 {
			sig.gives = text
		} else {
			sig.takes = append(sig.takes, text)
		}
	}
	return sig
}

// composite returns the name of a struct, a union or an enum, which it declares the first time, or writes
// an array.
func (w *writer) composite(id int, n node, owner string) (string, string) {
	tag := n.fields["tag"]
	if tag == "DW_TAG_array_type" {
		return w.array(n, owner)
	}
	if name, known := w.called[id]; known {
		return name, ""
	}
	name := n.fields["name"]
	switch tag {
	case "DW_TAG_structure_type":
		name = tagged("struct_", name)
	case "DW_TAG_union_type":
		name = tagged("union_", name)
	case "DW_TAG_enumeration_type":
		name = tagged("enum_", name)
	default:
		return "", "type that comeback does not have"
	}
	if name == "struct___va_list_tag" || name == "struct___va_list" {
		return "", "va_list"
	}
	if name == "" {
		name = owner
	}
	if name == "" {
		name = w.typedefOf(id)
	}
	switch wanted := w.wanted[id]; {
	case wanted != "":
		name = w.declare(wanted)
	case name == "":
		return "", "type without a name"
	case isOurs(name) && !w.used[name]:
		name = w.declare(name)
	case isOurs(name):
		// The program asks for that name, and what it means is another type (see typeNamed).
		name = w.unused(name + "_of_c")
	default:
		if name = inLetters(name); name == "" {
			return "", "type without a name"
		}
		name = w.unused(name)
	}
	w.called[id] = name
	switch tag {
	case "DW_TAG_enumeration_type":
		w.enum(n, name)
	case "DW_TAG_union_type":
		w.union(id, n, name)
	default:
		w.structure(id, n, name)
	}
	if kindOf(n) != "" && !w.opaque[name] {
		if text := w.spelled(id); text != "" {
			w.made.Spelled = append(w.made.Spelled, Spelled{Name: name, C: text})
		}
	}
	return name, ""
}

// allOf writes all that C has in a type, so that two headers can be compared: the names, the places and the sizes of the
// fields, also of those that comeback does not see. seen has the structs and the unions that are written already.
func (w *writer) allOf(id int, seen map[int]int) string {
	id = w.plain(id, true)
	n := w.facts.at(id)
	text := strings.Join([]string{n.fields["tag"], n.fields["name"], n.fields["size"], n.fields["align"], n.fields["encoding"], n.fields["flags"]}, " ")
	switch n.fields["tag"] {
	case "DW_TAG_array_type":
		lengths, _ := w.lengths(n)
		return text + lengths + w.allOf(n.ref("baseType"), seen)
	case "DW_TAG_volatile_type", "DW_TAG_atomic_type", "DW_TAG_enumeration_type":
		return text + " of " + w.allOf(n.ref("baseType"), seen)
	}
	if kindOf(n) == "" {
		return text
	}
	if number, is := seen[id]; is {
		return "the same as " + strconv.Itoa(number)
	}
	seen[id] = len(seen)
	for _, m := range w.members(n) {
		text += "; " + strings.Join([]string{m.fields["name"], m.fields["offset"], m.fields["size"], m.fields["flags"]}, " ") + " " + w.allOf(m.ref("baseType"), seen)
	}
	return "{" + text + "}"
}

// typedefOf returns the typedef that names a type without another name, which may be met first through a typedef for a
// pointer to it, and nothing where there is none.
func (w *writer) typedefOf(id int) string {
	for _, n := range w.facts.nodes {
		if n.fields["tag"] == "DW_TAG_typedef" && !w.facts.inFunction(n) && w.plain(n.ref("baseType"), false) == id {
			return Writable(n.fields["name"])
		}
	}
	return ""
}

func tagged(kind string, name string) string {
	if name == "" {
		return ""
	}
	return kind + name
}

// namedAs returns the name under which the file declares the type that the program has a name for, or nothing
// where it declares none.
func (w *writer) namedAs(name string) string {
	if id, known := w.named[name]; known {
		return w.called[id]
	}
	return ""
}

// hasMember reports whether the type that the program has a name for is an enum with a member. Another type may have
// that name in the program: a header with the typedefs `type` and `type_` has two that it writes alike.
func (w *writer) hasMember(name string, member string) bool {
	id, known := w.named[name]
	if !known || w.called[id] == "" {
		return false
	}
	for _, part := range w.facts.at(w.facts.at(id).ref("elements")).parts {
		if e := w.facts.at(part); e.kind == "DIEnumerator" && e.fields["name"] == member {
			return true
		}
	}
	return false
}

// isBool reports whether an enum that the program has a name for says that its members are of type `_Bool`.
func (w *writer) isBool(name string) bool {
	id, known := w.named[name]
	n := w.facts.at(id)
	return known && n.fields["tag"] == "DW_TAG_enumeration_type" && w.facts.at(w.plain(n.ref("baseType"), true)).fields["name"] == "_Bool"
}

func (w *writer) array(n node, owner string) (string, string) {
	if n.has("DIFlagVector") {
		return "", "vector"
	}
	text, why := w.typeOf(n.ref("baseType"), owner)
	if why != "" {
		return "", why
	}
	if w.opaque[text] {
		return "", "array of `" + w.shown(text) + "`"
	}
	lengths, known := w.lengths(n)
	if !known {
		return "", "array without a length"
	}
	// Where the elements ask for a place, C makes the array longer, or each row of it, and what follows begins behind that.
	if row := n.ref("baseType"); w.held(row) != w.size(row) || w.heldBy(n) != w.sizeOf(n) {
		return "", "array that is longer in C than its elements"
	}
	return lengths + text, ""
}

// lengths is what stands in front of the type of the elements of an array, and whether C says how many there are.
func (w *writer) lengths(n node) (string, bool) {
	text := ""
	for _, part := range w.facts.at(n.ref("elements")).parts {
		count, err := strconv.ParseInt(w.facts.at(part).fields["count"], 10, 64)
		if err != nil || count < 0 {
			return "", false
		}
		text += "[" + strconv.FormatInt(count, 10) + "]"
	}
	return text, true
}

// anywhere returns the type for a value that C has at any address, as in a packed struct: its bytes, and two methods
// that read and write the value whole. An address inside of it is nothing that a program can use, since what is read
// through a pointer lies at a multiple. An array keeps its elements, each of them such a value, so that an index means
// what it means in C. owner names what has no name in C.
func (w *writer) anywhere(id int, owner string) string {
	if n := w.facts.at(w.plain(id, true)); n.fields["tag"] == "DW_TAG_array_type" {
		if lengths, known := w.lengths(n); known {
			return lengths + w.anywhere(n.ref("baseType"), owner)
		}
	}
	value, _ := w.typeOf(id, owner)
	if known := w.packs[value]; known != "" {
		return known
	}
	name, words := "packed", map[string]bool{}
	for _, word := range wordsOf(value) {
		words[word] = true
		if word != w.ofC && word != w.raw && word != "func" {
			name += "_" + word
		}
	}
	name = w.unused(name)
	w.packs[value] = name
	free := func(word string) string {
		for words[word] || word == w.ofC || word == w.raw || word == name {
			word += "_"
		}
		return word
	}
	p, v := free("p"), free("v")
	at := "*" + w.raw + ".Ptr[" + name + "](" + w.raw + ".Addr(&" + v + "))"
	text := "type " + name + " struct {\n\tbytes [" + strconv.FormatInt(w.size(id), 10) + "]uint8\n}\n"
	text += "\nfunc (" + p + " " + name + ") Get() " + value + " {\n\tvar " + v + " " + value + "\n\tunsafe { " + at + " = " + p + " }\n\treturn " + v + "\n}\n"
	text += "\nfunc (" + p + " inout " + name + ") Set(" + v + " " + value + ") {\n\tunsafe { " + p + " = " + at + " }\n}\n"
	w.made.Types = append(w.made.Types, Declared{Name: name, Text: text})
	w.made.Packed = append(w.made.Packed, name)
	if !w.exact(id) {
		w.holdsMore(name, "it has the bytes of a value, and equal values may differ in those")
	}
	return name
}

// held returns of how many bytes a value of a type is in comeback, where the elements of an array lie side by side. C
// makes an array longer whose elements ask for a place, `typedef char six[6] __attribute__((aligned(4)))`.
func (w *writer) held(id int) int64 {
	if n := w.facts.at(w.plain(id, true)); n.fields["tag"] == "DW_TAG_array_type" {
		return w.heldBy(n)
	}
	return w.size(id)
}

func (w *writer) heldBy(n node) int64 {
	bytes := w.held(n.ref("baseType"))
	for _, part := range w.facts.at(n.ref("elements")).parts {
		bytes *= max(w.facts.at(part).bits("count"), 0)
	}
	return bytes
}

func (w *writer) enum(n node, name string) {
	under, why := w.typeOf(n.ref("baseType"), "")
	asked, own := n.bits("align")/8, w.ours(n.ref("baseType"))
	switch {
	case n.has("DIFlagFwdDecl") && n.bits("size") > 0:
		w.hide(name, "C declares it without its members, and what clang tells of it leaves out the type of its numbers")
	case n.has("DIFlagFwdDecl"):
		w.hide(name, "C declares it and does not say what is in it")
	case why != "":
		w.hide(name, "its values are numbers of "+strconv.FormatInt(n.bits("size"), 10)+" bits in C, for which comeback has no type")
	case asked > own:
		w.loose(name, asked, own)
	}
	if w.opaque[name] {
		under = "struct{}"
	}
	w.made.Types = append(w.made.Types, Declared{Name: name, Text: "type " + name + " " + under + "\n"})
}

// size returns how many bytes a type takes in C.
func (w *writer) size(id int) int64 {
	n := w.facts.at(w.plain(id, true))
	if tag := n.fields["tag"]; tag == "DW_TAG_volatile_type" || tag == "DW_TAG_atomic_type" {
		return w.size(n.ref("baseType"))
	}
	return w.sizeOf(n)
}

func (w *writer) sizeOf(n node) int64 { return (n.bits("size") + 7) / 8 }

// placed returns of how many bytes a typedef, or an enum, says that the place of a value is a multiple, and 0 where
// none does: `typedef int word __attribute__((aligned(1)))`. An array lies where its elements do.
func (w *writer) placed(id int) int64 {
	for {
		n := w.facts.at(w.plain(id, false))
		if asked := n.bits("align") / 8; asked > 0 && kindOf(n) == "" {
			return asked
		}
		if tag := n.fields["tag"]; tag != "DW_TAG_typedef" && tag != "DW_TAG_array_type" {
			return 0
		}
		id = n.ref("baseType")
	}
}

// members returns the fields of a struct or a union.
func (w *writer) members(n node) []node {
	found := []node{}
	for _, part := range w.facts.at(n.ref("elements")).parts {
		if m := w.facts.at(part); m.fields["tag"] == "DW_TAG_member" {
			found = append(found, m)
		}
	}
	return found
}

// hide makes a type one that stands behind a raw pointer only.
func (w *writer) hide(name string, why string) {
	w.opaque[name] = true
	w.made.Opaque = append(w.made.Opaque, Reason{Name: name, Why: why})
}

// loose makes a type one that stands behind a raw pointer only, since C places its values where comeback does not.
// A pointer to one is an `unsafe.Pointer` in what the header declares (see pointerTo).
func (w *writer) loose(name string, asked int64, own int64) {
	w.hide(name, "C places it at a multiple of "+strconv.FormatInt(asked, 10)+" bytes, and comeback at one of "+strconv.FormatInt(own, 10))
	w.made.Opaque[len(w.made.Opaque)-1].Loose = true
}

// holdsMore says that a value of a type has more in it than comeback sees.
func (w *writer) holdsMore(name string, why string) {
	if !w.partial[name] {
		w.partial[name] = true
		w.made.Partial = append(w.made.Partial, Reason{Name: name, Why: why})
	}
}

// place returns of how many bytes the place of a struct or a union is a multiple in comeback, and says why C
// alone makes a value of one, where it does.
func (w *writer) place(id int, n node, name string) int64 {
	asked := w.asked[id]
	switch {
	case n.has("DIFlagFwdDecl"):
		w.hide(name, "C declares it and does not say what is in it")
	case asked == 0:
		w.whole = append(w.whole, id)
		w.hide(name, "clang does not say at which places C puts one")
	case asked > mostAligned:
		w.hide(name, "C places it at a multiple of "+strconv.FormatInt(asked, 10)+" bytes, and comeback at one of "+strconv.Itoa(mostAligned))
	default:
		if field := w.endless(n); field != "" {
			w.hide(name, "it ends in the array `"+field+"`, whose length C does not say")
		}
	}
	w.aligned[name] = min(max(asked, 1), mostAligned)
	return w.aligned[name]
}

// endless returns the array without a length in which a struct ends, or a struct at its end, and else nothing. In
// a union any field may be the last one.
func (w *writer) endless(n node) string {
	members := w.members(n)
	for i, m := range members {
		if i+1 < len(members) && n.fields["tag"] != "DW_TAG_union_type" {
			continue
		}
		under := w.facts.at(w.plain(m.ref("baseType"), true))
		if under.fields["tag"] == "DW_TAG_array_type" {
			for _, part := range w.facts.at(under.ref("elements")).parts {
				if count, err := strconv.ParseInt(w.facts.at(part).fields["count"], 10, 64); err != nil || count <= 0 {
					return m.fields["name"]
				}
			}
		} else if field := w.endless(under); kindOf(under) != "" && field != "" {
			return field
		}
	}
	return ""
}

// union declares a union as room of its size. comeback does not know which of its fields has a value.
func (w *writer) union(id int, n node, name string) {
	at := w.begin(name)
	size, align := w.size(id), w.place(id, n, name)
	w.holdsMore(name, "it is a union, and comeback does not know which of its fields has a value")
	for _, m := range w.inside(n, 0) {
		field := Writable(m.name)
		r := Refusal{
			Name:    name + "." + field,
			Message: "`" + field + "` is a field of a union of C, which cannot be selected",
			Label:   "comeback does not know which field of `" + w.shown(name) + "` has a value",
			Help:    []string{"convert its address: `" + w.raw + ".Ptr[T](" + w.raw + ".Pointer(" + w.raw + ".Addr(&u)))`, with the type of `" + field + "` for `T`", "or write a function of C that returns the field"},
		}
		if m.at != 0 {
			r.Help = []string{"write a function of C that returns the field, in a `.c` file of the package"}
		}
		w.refuse(r)
	}
	if w.opaque[name] {
		w.finish(at, "type "+name+" struct{}\n")
		return
	}
	w.finish(at, "type "+name+" struct {\n\t_ ["+strconv.FormatInt(size/align, 10)+"]uint"+strconv.FormatInt(align*8, 10)+"\n}\n")
	w.made.Layouts = append(w.made.Layouts, Layout{Name: name, Size: size, Align: align, Fields: []Field{}, Whole: w.allOf(id, map[int]int{})})
}

// begin gives a type its place among the declarations, and finish its text: the types that it names are
// declared in between.
func (w *writer) begin(name string) int {
	w.made.Types = append(w.made.Types, Declared{Name: name})
	return len(w.made.Types) - 1
}

func (w *writer) finish(at int, text string) {
	d := w.made.Types[at]
	d.Text = text
	w.made.Types[at] = d
}

// item is a field of a struct that comeback can name.
type item struct {
	name  string
	text  string
	id    int // of its type
	at    int64
	size  int64
	align int64
	exact bool // two values are equal where their bytes are
}

// structure declares a struct with each field where C has it.
func (w *writer) structure(id int, n node, name string) {
	place := w.begin(name)
	size, align := w.size(id), w.place(id, n, name)
	items := w.items(n, 0, name, w.fieldNames(n))
	sort.SliceStable(items, func(i, j int) bool { return items[i].at < items[j].at })
	layout := Layout{Name: name, Size: size, Align: align, Fields: []Field{}, Whole: w.allOf(id, map[int]int{})}
	lines := []string{}
	end, most := int64(0), int64(1)
	gap := func(to int64) {
		if to > end {
			lines = append(lines, "\t_ ["+strconv.FormatInt(to-end, 10)+"]uint8\n")
		}
	}
	for i, f := range items {
		if f.align <= align && f.at%f.align == 0 {
			continue
		}
		// It is packed: comeback would read it with an instruction that wants it at a multiple.
		items[i].text, items[i].align = w.anywhere(f.id, name+"_"+f.name), 1
		if !f.exact {
			w.holdsMore(name, "its field `"+f.name+"` lies at a place where comeback has only the bytes of it, and equal values may differ in those")
		}
	}
	for _, f := range items {
		most = max(most, f.align)
		if w.partial[name] || (end+f.align-1)/f.align*f.align != f.at {
			// What C keeps there goes along where a value is copied.
			gap(f.at)
		}
		lines = append(lines, "\t"+f.name+" "+f.text+"\n")
		layout.Fields = append(layout.Fields, Field{Name: f.name, At: f.at})
		end = f.at + f.size
	}
	if !w.opaque[name] {
		if w.partial[name] || (end+align-1)/align*align != size {
			gap(size)
		}
		if most < align {
			whole := []string{"\t_ [0]uint" + strconv.FormatInt(align*8, 10) + "\n"}
			whole = append(whole, lines...)
			lines = whole
		}
		w.made.Layouts = append(w.made.Layouts, layout)
	}
	if len(lines) == 0 {
		w.finish(place, "type "+name+" struct{}\n")
		return
	}
	w.finish(place, "type "+name+" struct {\n"+strings.Join(lines, "")+"}\n")
}

// items returns the fields of a struct. Those of a struct in it that has no name are fields of its own, as
// C has them.
func (w *writer) items(n node, base int64, owner string, taken map[string]bool) []item {
	found := []item{}
	written := func(field string) string {
		name := Writable(field)
		for name != field && taken[name] {
			// The struct has a `type_` beside its `type`.
			name += "_"
		}
		return name
	}
	refuse := func(field string, message string, label string, help string) {
		w.holdsMore(owner, "C has the field `"+field+"` in it, which comeback does not see")
		w.refuse(Refusal{Name: owner + "." + written(field), Message: "the field `" + written(field) + "` of `" + w.shown(owner) + "` " + message, Label: label, Help: []string{help}})
	}
	const write = "write a function of C that reads it, and one that sets it, in a `.c` file of the package"
	for _, m := range w.members(n) {
		field := m.fields["name"]
		at := base + m.bits("offset")/8
		under := w.facts.at(w.plain(m.ref("baseType"), true))
		if m.has("DIFlagBitField") {
			if field != "" {
				refuse(field, "is a bit field, which has no address", "C keeps it in "+strconv.FormatInt(m.bits("size"), 10)+" bits of a number", write)
			}
			continue
		}
		if field == "" && under.fields["tag"] == "DW_TAG_structure_type" {
			found = append(found, w.items(under, at, owner, taken)...)
			continue
		}
		if field == "" {
			for _, inner := range w.inside(under, 0) {
				refuse(inner.name, "lies in a union without a name", "comeback does not know which field of the union has a value", write)
			}
			continue
		}
		text, why := w.typeOf(m.ref("baseType"), owner+"_"+field)
		if why == "" && w.opaque[text] {
			why = "`" + w.shown(text) + "`, which stands behind a raw pointer only"
		} else if why != "" {
			why = article(why)
		}
		if field == "_" {
			refuse(field, "has no name in comeback, where `_` stands for what nothing refers to", "this cannot be written", write)
			continue
		}
		if !isName(field) {
			refuse(field, "has a sign in its name that no name of comeback has", "this cannot be written", write)
			continue
		}
		if why == "an array without a length" || strings.HasPrefix(text, "[0]") {
			refuse(field, "is an array without a length", "only C knows how many elements stand here", "write a function of C that returns the address of its first element, in a `.c` file of the package")
			continue
		}
		if why != "" {
			refuse(field, "is "+why, "comeback has no type for it", write)
			continue
		}
		w.fielded[owner] = append(w.fielded[owner], [2]string{written(field), field})
		found = append(found, item{name: written(field), text: text, id: m.ref("baseType"), at: at, size: w.held(m.ref("baseType")), align: w.ours(m.ref("baseType")), exact: w.exact(m.ref("baseType"))})
	}
	return found
}

// exact reports whether two values of a type are equal where their bytes are: whole numbers, pointers, and arrays of
// them. A number with a fraction has two zeros, and a struct may have bytes between its fields.
func (w *writer) exact(id int) bool {
	n := w.facts.at(w.plain(id, true))
	switch n.fields["tag"] {
	case "DW_TAG_array_type":
		return w.exact(n.ref("baseType"))
	case "DW_TAG_pointer_type", "DW_TAG_enumeration_type":
		return true
	}
	encoding := n.fields["encoding"]
	return n.kind == "DIBasicType" && (strings.HasPrefix(encoding, "DW_ATE_signed") || strings.HasPrefix(encoding, "DW_ATE_unsigned"))
}

// inside returns the fields that C selects of a struct or a union, with those of a struct or a union in it that has
// no name, and the bits in front of each.
func (w *writer) inside(n node, base int64) []item {
	found := []item{}
	for _, m := range w.members(n) {
		at := base + m.bits("offset")
		if name := m.fields["name"]; name != "" {
			found = append(found, item{name: name, at: at})
		} else if !m.has("DIFlagBitField") {
			found = append(found, w.inside(w.facts.at(w.plain(m.ref("baseType"), true)), at)...)
		}
	}
	return found
}

// fieldNames returns the names of the fields of a struct, with those of a struct or a union in it that has no name.
func (w *writer) fieldNames(n node) map[string]bool {
	names := map[string]bool{}
	for _, m := range w.members(n) {
		if m.fields["name"] != "" {
			names[m.fields["name"]] = true
			continue
		}
		for inner := range w.fieldNames(w.facts.at(w.plain(m.ref("baseType"), true))) {
			names[inner] = true
		}
	}
	return names
}

// placeInC returns of how many bytes the place of a value is a multiple in C. For a number or a pointer that is the same as
// in comeback.
func (w *writer) placeInC(id int) int64 {
	if asked := w.asked[w.plain(id, true)]; asked > mostAligned {
		return asked
	}
	return w.ours(id)
}

// ours returns of how many bytes the place of a value is a multiple in comeback.
func (w *writer) ours(id int) int64 {
	id = w.plain(id, true)
	n := w.facts.at(id)
	switch n.fields["tag"] {
	case "DW_TAG_array_type":
		return w.ours(n.ref("baseType"))
	case "DW_TAG_structure_type", "DW_TAG_union_type":
		return max(w.aligned[w.called[id]], 1)
	case "DW_TAG_enumeration_type":
		return w.ours(n.ref("baseType"))
	}
	// A number or a pointer: C places a field of one there as well, or it is told by its offset.
	return min(max(w.size(id), 1), mostAligned)
}

// typeNamed declares a type that the program names.
func (w *writer) typeNamed(n Name, id int) {
	text, why := w.typeOf(id, "")
	kind := ""
	if why != "" {
		kind = article(why)
	}
	switch {
	case why == "volatile" || why == "_Atomic":
		kind = article(why+" type") + " of C"
	case !strings.HasPrefix(why, "array of ") && !strings.Contains(why, " in C "):
		kind += " of C"
	}
	switch {
	case why == "void":
		w.refuse(Refusal{
			Name:    n.Written,
			Message: "`" + n.C + "` is another name for `void`, which is the type of no value",
			Label:   "a program has a pointer to one, and no value",
			Help:    []string{"write `" + w.raw + ".Pointer` where C has `" + n.C + " *`"},
		})
	case why != "":
		w.refuse(Refusal{
			Name:    n.Written,
			Message: "`" + n.C + "` is " + kind + ", for which comeback has no type",
			Label:   "no value of this type crosses",
			Notes:   []string{"what the header has besides it can be used"},
			Help:    []string{"write a function of C that takes and returns something else, in a `.c` file of the package; a pointer to one is an `unsafe.Pointer`"},
		})
	case w.opaque[text] && (text == n.Written || w.renamed(n.Written, text)) && w.placed(id) > w.placeInC(id):
		// It is the only name of the struct, and a pointer to it is one to anything all the same (see pointerTo).
		for i := range w.made.Opaque {
			w.made.Opaque[i].Loose = w.made.Opaque[i].Loose || w.made.Opaque[i].Name == text
		}
	case w.placed(id) > w.placeInC(id):
		// `typedef double pair[2] __attribute__((aligned(16)))`: an alias would let a value of it stand elsewhere.
		name := w.declare(n.Written)
		w.made.Types = append(w.made.Types, Declared{Name: name, Text: "type " + name + " struct{}\n"})
		w.loose(name, w.placed(id), w.ours(id))
	case text != n.Written && !w.renamed(n.Written, text):
		name := w.declare(n.Written)
		w.made.Rest = append(w.made.Rest, "type "+name+" = "+text+"\n")
	}
}

// renamed reports whether a type stands in the file under another name than the one that is asked for.
func (w *writer) renamed(name string, to string) bool {
	for _, r := range w.made.Renamed {
		if r.Name == name && r.To == to {
			return true
		}
	}
	return false
}

// article writes the words of C in what a type is with the quotes of a message, behind `a` or `an`.
func article(what string) string {
	switch what {
	case "va_list", "long double", "__int128", "unsigned __int128", "__float128", "_Float16", "__bf16", "volatile", "_Atomic":
		what = "`" + what + "`"
	}
	word, rest, _ := strings.Cut(what, " ")
	switch word {
	case "_Complex", "volatile", "_Atomic":
		what = "`" + word + "` " + rest
	}
	switch {
	case what == "`volatile`" || what == "`_Atomic`":
		return what
	case strings.IndexByte("aeio", what[0]) >= 0 || word == "_Atomic":
		return "an " + what
	}
	return "a " + what
}

// ---- Functions, constants and variables

// value declares a name that is no type.
func (w *writer) value(n Name, at int, refused map[int]bool) {
	number := strconv.Itoa(at)
	macro, isMacro := w.scan.macros[n.C]
	id, place := w.plain(w.typeBehind(ours+"a"+number), true), w.facts.globals[ours+"a"+number]
	// clang gave it this name, which no name of C is: a text, or a value that has no name, both of which have an address
	// as well.
	nameless := strings.Contains(place.value, "@.")
	switch {
	case !refused[lineOf(at, asPlace)] && !n.Tag && (!nameless || w.isWhole(id, place) || w.hasFields(id)):
		if w.facts.at(id).kind == "DISubroutineType" {
			if strings.HasPrefix(place.value, "@") {
				w.function(n, id, place.value)
			} else {
				// A macro stands for a function that has no name, only a place.
				w.constant(n, w.facts.globals[ours+"q"+number], macro)
			}
			return
		}
		if nameless {
			w.constant(n, place, macro)
			return
		}
		r := Refusal{
			Name:    n.Written,
			Message: "`" + n.C + "` is a variable of C, which a program cannot name",
			Label:   "this names a variable",
			Notes:   []string{"any thread of C may write to it, and nothing in comeback would know"},
			Help:    []string{"write a function of C that returns its address, in a `.c` file of the package, and declare that one: `void *address_of_" + n.C + "(void) { return (void *)&" + n.C + "; }`"},
		}
		if w.isConst(w.typeBehind(ours + "a" + number)) {
			r.Notes = []string{"C says that nothing writes to it, and its value is known when the program runs: only what a macro or an enum stands for is a constant here"}
			if kind := w.facts.at(id).kind; kind != "DICompositeType" {
				r.Help = []string{"write a function of C that returns it, in a `.c` file of the package, and declare that one: `__typeof__(" + n.C + ") value_of_" + n.C + "(void) { return " + n.C + "; }`"}
			}
		}
		w.refuse(r)
	case !refused[lineOf(at, asNumber)]:
		w.number(n, number)
	case !refused[lineOf(at, asValue)]:
		w.constant(n, w.facts.globals[ours+"q"+number], macro)
	case isMacro && macro.params:
		w.refuse(Refusal{
			Name:    n.Written,
			Message: "`" + n.C + "` is a macro with parameters, which only C can use",
			Label:   "this names a macro",
			Notes:   []string{"a macro is text that C puts in the place of its name, and has no types"},
			Help:    []string{"write a function of C around it, in a `.c` file of the package, and declare that one"},
		})
	case isMacro:
		w.noConstant(n, macro)
	}
}

// given declares what the header says of a name that a function of the program has for C, so that the two are compared,
// or says why they cannot be. A type, a macro and a `static` function of the header are nothing that the linker knows
// by this name.
func (w *writer) given(n Name, at int, refused map[int]bool) {
	number := strconv.Itoa(at)
	id, place := w.plain(w.typeBehind(ours+"a"+number), true), w.facts.globals[ours+"a"+number]
	symbol, _ := nameAt(place.value)
	name, marked := strings.CutPrefix(symbol, "\x01")
	label := n.C
	if w.facts.apple {
		label = "_" + n.C // as the linker of macOS knows it, which a header writes out, and clang then marks
	}
	if w.facts.never[w.facts.groups[symbol]] && !w.facts.inner[symbol] && (!marked && name == n.C || marked && name == label) {
		w.made.Never = append(w.made.Never, n.C)
	}
	_, declared := w.scan.params[n.C]
	other := w.scan.otherOf(label, n.C)
	switch {
	case w.taken[n.C] != "" && (other == "" || other == w.taken[n.C] && len(w.scan.labels[label]) == 1 && !w.scan.others[n.C]):
		return // the program takes the function as well, so the file declares it, and nothing else has the name
	case other != "":
		w.refuse(Refusal{Message: "`" + other + "` has the name `" + n.C + "` for the linker"})
	case w.scan.static[n.C] || w.scan.types[n.C] || w.facts.inner[symbol]:
		return
	case refused[lineOf(at, asGiven)] && (declared || w.scan.others[n.C]):
		w.refuse(Refusal{Message: "`" + n.C + "` is declared in a way in which clang gives out no address of it"})
	case refused[lineOf(at, asGiven)] && w.scan.inside[n.C]:
		w.refuse(Refusal{Message: "`" + n.C + "` is declared in the body of a function only, where nothing can ask for it"})
	case refused[lineOf(at, asGiven)] || !strings.HasPrefix(place.value, "@") || !marked && name != n.C || marked && name != label:
		return
	case w.facts.at(id).kind == "DISubroutineType":
		if w.function(n, id, place.value) {
			w.made.Given = append(w.made.Given, n.Written)
			return
		}
	default:
		w.refuse(Refusal{Message: "`" + n.C + "` is a variable"})
	}
	// It is the last one. Those before it are about the fields of a type that the function names, for instance, which
	// it hands on all the same.
	r := &w.made.Refused[len(w.made.Refused)-1]
	r.ForC, r.Help = n.C, []string{}
	if w.signature(id, "").why == notSaid {
		r.Help = []string{"where the header can be changed, write between the brackets what the function takes, or `void` for nothing"}
	}
}

// isWhole reports whether an address without a name is that of an array: of a whole text, `"abc"`, and not of one
// element, `"abc"[1]`, nor of something else that C reads there, `*(int *)"abcd"`.
func (w *writer) isWhole(id int, place global) bool {
	symbol, _ := nameAt(place.value)
	text, isText := w.facts.texts[symbol]
	n := w.facts.at(id)
	return n.fields["tag"] == "DW_TAG_array_type" && (!isText || w.sizeOf(n) == int64(len(text))+1)
}

// hasFields reports whether a type is a struct or a union.
func (w *writer) hasFields(id int) bool {
	tag := w.facts.at(id).fields["tag"]
	return tag == "DW_TAG_structure_type" || tag == "DW_TAG_union_type"
}

// noConstant refuses a macro that stands for nothing that a program can have.
func (w *writer) noConstant(n Name, m macro) {
	r := Refusal{
		Name:    n.Written,
		Message: "`" + n.C + "` is a macro that stands for no constant",
		Label:   "this names a macro",
		Notes:   []string{"it stands for " + standsFor(m.body)},
		Help:    []string{"write a function of C that uses it, in a `.c` file of the package, and declare that one"},
	}
	switch found, is := w.scan.changes[n.C]; {
	case is && found >= 0:
		c := changing[found]
		r.Notes = append(r.Notes, "`"+c.word+"` is something else "+c.when+", so it is no constant of the header")
	case is && found == pragmas:
		r.Notes = append(r.Notes, "the `_Pragma` in it may change what another name of the header means")
	case is && found == several:
		r.Notes = append(r.Notes, "a comma in it stands outside of brackets, so it is a list, and no single value or type")
	}
	w.refuse(r)
}

// isConst reports whether nothing may write to a variable of a type.
func (w *writer) isConst(id int) bool {
	for {
		n := w.facts.at(id)
		switch n.fields["tag"] {
		case "DW_TAG_const_type":
			return true
		case "DW_TAG_typedef", "DW_TAG_array_type":
			id = n.ref("baseType")
		default:
			return false
		}
	}
}

// standsFor writes the text of a macro for a message.
func standsFor(body string) string {
	const most = 60
	switch {
	case body == "":
		return "nothing"
	case len(body) > most:
		return "a text of " + strconv.Itoa(len(body)) + " bytes"
	}
	return "`" + body + "`"
}

// function declares a function, and reports whether it did. target is the name that the linker knows, as the IR has it.
func (w *writer) function(n Name, id int, target string) bool {
	symbol, _ := nameAt(target)
	never := w.facts.never[w.facts.groups[symbol]]
	sig := w.signature(id, "")
	if w.scan.keepsOther(n.C, n.Given) && sig.why == "" {
		sig.why = otherWay
	}
	if sig.why != "" {
		r := Refusal{Name: n.Written, Label: "no call of it can be written"}
		switch {
		case sig.whole != "":
			r.Message = "`" + n.C + "` takes or returns " + sig.why + ", and that type stands behind a raw pointer only"
			for _, o := range w.made.Opaque {
				if o.Name == sig.whole {
					r.Notes = []string{"no value of `" + w.shown(o.Name) + "` stands in comeback: " + o.Why}
				}
			}
		case sig.why == notSaid:
			r.Message = "`" + n.C + "` is declared without its parameters"
			r.Label = "nobody knows what it takes"
			r.Notes = []string{"empty brackets behind the name of a function say nothing about its parameters in C, where `(void)` says that it takes none"}
		case sig.why == otherWay:
			r.Message = "`" + n.C + "` is called in another way than the functions of C are"
		default:
			r.Message = "`" + n.C + "` takes or returns " + article(sig.why) + ", for which comeback has no type"
		}
		r.Help = []string{"write a function of C around it that takes and returns something else, in a `.c` file of the package, and declare that one"}
		w.refuse(r)
		return false
	}
	given, marked := strings.CutPrefix(symbol, "\x01")
	switch inner := w.facts.inner[symbol] || marked && !strings.HasPrefix(given, "_"); {
	case inner && (sig.any || sig.value):
		// cb writes the function of C for each call, or for the values that cross.
		symbol, sig.value = w.around(n.C), true
	case inner:
		symbol = w.wrapped(n.C, id)
	case marked:
		// The header gives the name that the linker of macOS knows, and that has a `_` before the one of C.
		symbol = given[1:]
	}
	if symbol != n.Written && !syntax.IsNameOfC(symbol) {
		// A header can give a function any text for its name in the program, also one with ends of lines and
		// declarations of comeback in it. Only a name goes into the file with the declarations.
		w.refuse(Refusal{
			Name:    n.Written,
			Message: "the header gives `" + n.C + "` a name for the linker that no program of comeback can write",
			Label:   "no call of it can be written",
			Notes:   []string{"the name is " + quoted(symbol) + ": a name of C has letters, digits, `_` and `$`"},
			Help:    []string{"write a function of C around it, in a `.c` file of the package, and declare that one"},
		})
		return false
	}
	name := w.declare(n.Written)
	names := w.parameters(n.C, len(sig.takes))
	params := []string{}
	for i, kind := range sig.takes {
		params = append(params, names[i]+" "+kind)
	}
	if sig.any {
		params = append(params, "...")
	}
	if sig.value {
		w.made.Through = append(w.made.Through, Spelled{Name: symbol, C: n.C, Of: name})
	}
	text := ""
	if symbol != name {
		text = "//cb:symbol " + symbol + "\n"
	}
	w.made.Rest = append(w.made.Rest, text+"extern func "+name+"("+strings.Join(params, ", ")+")"+sig.result()+"\n")
	w.taken[symbol] = n.C
	if never {
		w.made.Ends = append(w.made.Ends, symbol)
	}
	return true
}

// quoted writes a text of a header for a message, in one line that is not long.
func quoted(text string) string {
	const most = 60
	if len(text) > most {
		return "a text of " + strconv.Itoa(len(text)) + " bytes"
	}
	return "`" + strings.Trim(strconv.Quote(text), "\"") + "`"
}

// parameters returns names for the parameters of a function: those of the header, where it has them.
func (w *writer) parameters(function string, count int) []string {
	names, seen := []string{}, map[string]bool{}
	known := w.scan.params[function]
	for i := range count {
		name := ""
		if i < len(known) && len(known) == count {
			name = strings.TrimLeft(known[i], "_")
		}
		if name == "" || seen[name] || !isName(name) {
			name = "p" + strconv.Itoa(i+1)
		}
		for isKeyword(name) || seen[name] || isMode(name) {
			name += "_"
		}
		seen[name] = true
		names = append(names, name)
	}
	return names
}

// isMode reports whether a word means something in front of the type of a parameter.
func isMode(name string) bool {
	return name == "sink" || name == "inout" || name == "once" || name == "shared"
}

// around returns the name of a function of C that cb writes around one of the header.
func (w *writer) around(name string) string {
	symbol := w.label + "_" + name
	if !syntax.IsNameOfC(symbol) {
		// Each function that is written before it takes a line.
		symbol = w.label + "_" + strconv.Itoa(strings.Count(w.made.C, "\n")+len(w.made.Through))
	}
	return symbol
}

// wrapped writes a function of C that calls one that has its body in the header, and returns its name.
func (w *writer) wrapped(name string, id int) string {
	symbol := w.around(name)
	gives, params, args := "void", []string{}, []string{}
	for i, part := range w.facts.at(w.facts.at(id).ref("types")).parts {
		if part == null {
			continue
		}
		kind := w.inC(part)
		if i == 0 {
			gives = kind
			continue
		}
		// The header may have a macro of any other name.
		arg := "cb_p" + strconv.Itoa(i)
		params = append(params, kind+" "+arg)
		args = append(args, arg)
	}
	if len(params) == 0 {
		params = append(params, "void")
	}
	call := "(" + name + ")(" + strings.Join(args, ", ") + ");"
	if gives != "void" {
		call = "return (" + gives + ")" + call
	}
	w.made.C += gives + " " + symbol + "(" + strings.Join(params, ", ") + ") { " + call + " }\n"
	return symbol
}

// inC writes a type of a signature for a function of C that passes it on: one that crosses in the same way.
func (w *writer) inC(id int) string {
	n := w.facts.at(w.plain(id, true))
	switch {
	case n.fields["tag"] == "DW_TAG_volatile_type":
		return w.inC(n.ref("baseType"))
	case n.kind == "DIBasicType":
		return n.fields["name"]
	case n.fields["tag"] == "DW_TAG_enumeration_type":
		return w.inC(n.ref("baseType"))
	}
	return "void *"
}

// number declares a constant that is a whole number: one of an enum, or a macro.
func (w *writer) number(n Name, at string) {
	value := ""
	for _, part := range w.facts.at(w.facts.at(w.aboutGlobal(ours + "v" + at)).ref("elements")).parts {
		if e := w.facts.at(part); e.fields["name"] == ours+"e"+at {
			value = e.fields["value"]
		}
	}
	if value == "" {
		return
	}
	if g := w.facts.globals[ours+"q"+at]; w.basicOf(g).bits("size") > 64 {
		// An enum has no room for all of it.
		value = g.value
		_, signed := strconv.ParseInt(value, 10, 64)
		if _, err := strconv.ParseUint(value, 10, 64); err != nil && signed != nil {
			w.refuse(Refusal{
				Name:    n.Written,
				Message: "`" + n.C + "` stands for a number of more than 64 bits, which is no constant in comeback",
				Label:   "this names a macro",
				Notes:   []string{"it stands for " + standsFor(w.scan.macros[n.C].body)},
				Help:    []string{"write a function of C that returns it in parts, in a `.c` file of the package, and declare that one"},
			})
			return
		}
	}
	name, kind := w.declare(n.Written), ""
	if of := w.scan.enums[n.C]; of != "" {
		if _, isMacro := w.scan.macros[n.C]; !isMacro && w.hasMember(of, n.C) && !w.opaque[w.namedAs(of)] {
			kind = " " + w.namedAs(of)
			if w.isBool(of) {
				value = strconv.FormatBool(value != "0")
			}
		}
	}
	w.made.Rest = append(w.made.Rest, "const "+name+kind+" = "+value+"\n")
}

// constant declares a macro that stands for a text or for a number with a fraction.
func (w *writer) constant(n Name, g global, m macro) {
	symbol, _ := nameAt(g.value)
	text, isText := w.facts.texts[symbol]
	switch {
	case isText && strings.Contains(text, never):
		w.refuse(Refusal{
			Name:    n.Written,
			Message: "`" + n.C + "` is a macro that stands for no constant",
			Label:   "this names a macro",
			Notes:   []string{"it stands for " + standsFor(m.body) + ", which is something else wherever and whenever it is read"},
			Help:    []string{"write a function of C that uses it, in a `.c` file of the package, and declare that one"},
		})
	case isText && strings.HasPrefix(g.value, "@") && !strings.HasPrefix(symbol, ".compoundliteral"):
		w.made.Rest = append(w.made.Rest, "const "+w.declare(n.Written)+" = "+strconv.Quote(text)+"\n")
	case isText || strings.HasPrefix(symbol, ".") || w.basicOf(g).fields["name"] == "complex":
		w.refuse(Refusal{
			Name:    n.Written,
			Message: "`" + n.C + "` stands for a value that is no constant in comeback",
			Label:   "this names a macro",
			Notes:   []string{"it stands for " + standsFor(m.body) + ": only a number, a text of `char` and an address that is a number are constants here"},
			Help:    []string{"keep it in a variable that is `static const`, in a `.c` file of the package, and declare a function of C that returns the address of that"},
		})
	case w.isNumber(g):
		value, exact := w.fraction(g)
		if exact {
			w.made.Rest = append(w.made.Rest, "const "+w.declare(n.Written)+" = "+value+"\n")
			return
		}
		w.refuse(Refusal{
			Name:    n.Written,
			Message: "`" + n.C + "` stands for " + value + ", which is no constant in comeback",
			Label:   "this names a macro",
			Notes:   []string{"it stands for " + standsFor(m.body)},
			Help:    []string{"write a function of C that returns it, in a `.c` file of the package, and declare that one"},
		})
	case w.isAddress(g):
		kind, _ := w.typeOf(w.facts.at(w.facts.at(g.about).ref("var")).ref("type"), "")
		w.made.Rest = append(w.made.Rest, "const "+w.declare(n.Written)+" "+kind+" = "+w.address(g)+"\n")
	default:
		w.refuse(Refusal{
			Name:    n.Written,
			Message: "`" + n.C + "` stands for the address of something, which is no constant in comeback",
			Label:   "this names a macro",
			Notes:   []string{"it stands for " + standsFor(m.body) + ": an address is a constant here only where C writes it as a number, as in `(void *)-1`"},
			Help:    []string{"write a function of C that returns it, in a `.c` file of the package, and declare that one"},
		})
	}
}

// isAddress reports whether a variable holds an address that is a number, such as the `(void *)-1` with which C
// says that something failed, and one of a type that comeback has.
func (w *writer) isAddress(g global) bool {
	if w.address(g) == "" {
		return false
	}
	_, why := w.typeOf(w.facts.at(w.facts.at(g.about).ref("var")).ref("type"), "")
	return why == ""
}

// address returns the number of the address that a variable holds, without a sign, and nothing for the address of
// something: `null` or `inttoptr (i64 -1 to ptr)`.
func (w *writer) address(g global) string {
	if g.value == "null" {
		return "0"
	}
	number, is := strings.CutPrefix(g.value, "inttoptr (i")
	size, number, _ := strings.Cut(number, " ")
	number, _, ends := strings.Cut(number, " to ptr)")
	if !is || !ends {
		return ""
	}
	if n, err := strconv.ParseInt(number, 10, 64); err == nil && size == "32" {
		return strconv.FormatUint(uint64(uint32(n)), 10)
	} else if err == nil {
		return strconv.FormatUint(uint64(n), 10)
	}
	if n, err := strconv.ParseUint(number, 10, 64); err == nil {
		return strconv.FormatUint(n, 10)
	}
	return ""
}

// basicOf returns the node of the type that a variable of the asking file has.
func (w *writer) basicOf(g global) node {
	return w.facts.at(w.plain(w.facts.at(w.facts.at(g.about).ref("var")).ref("type"), true))
}

// isNumber reports whether a variable holds a number with a fraction.
func (w *writer) isNumber(g global) bool {
	n := w.basicOf(g)
	return n.kind == "DIBasicType" && n.fields["encoding"] == "DW_ATE_float"
}

// fraction writes the number that a variable holds for comeback, with as many digits as it takes to mean the
// same one, and reports whether there is such a number. Otherwise the text says what the value is. The IR has
// a number with its digits where they are exact, `3.250000e+00`, and else with its bits: `0x` and those of
// a `double` whatever the type is, or `f0x` and those of the type.
func (w *writer) fraction(g global) (string, bool) {
	size := int(w.basicOf(g).bits("size"))
	if size != 32 && size != 64 {
		return article(w.basicOf(g).fields["name"]), false
	}
	for _, start := range []string{"+qnan", "-qnan", "+snan", "-snan"} {
		if strings.HasPrefix(g.value, start) {
			return "a NaN", false
		}
	}
	n, err := strconv.ParseFloat(g.value, size)
	if digits, is := strings.CutPrefix(g.value, "f0x"); is && size == 32 {
		bits, wrong := strconv.ParseUint(digits, 16, 32)
		n, err = float64(math.Float32frombits(uint32(bits))), wrong
	} else if digits, is := strings.CutPrefix(strings.TrimPrefix(g.value, "f"), "0x"); is {
		bits, wrong := strconv.ParseUint(digits, 16, 64)
		n, err = math.Float64frombits(bits), wrong
	}
	switch {
	case math.IsInf(n, 0):
		return "infinity", false
	case math.IsNaN(n):
		return "a NaN", false
	case err != nil:
		return "a number that cb cannot read", false
	}
	if n == 0 && math.Signbit(n) {
		return "-0.0", false
	}
	text := strconv.FormatFloat(n, 'g', -1, 64)
	if !strings.ContainsAny(text, ".e") {
		text += ".0"
	}
	return text, true
}
