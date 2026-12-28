package header

import (
	"strconv"
	"strings"
)

// A struct may be another one where a header stands before its own: a macro of that chooses what is in it. cb has
// clang describe the struct in both files, for a debugger, and compares what it says. Nothing has to be named for that.
// In the second file the name of a field may be a macro, or a word that is forbidden there.

// partInC is a field of a struct of C, or of a struct or a union in it. The struct itself is the first one.
type partInC struct {
	path string // the names that lead to it from the struct, with a dot before each, and what has none in brackets
	at   int64  // in bits, from the start of the struct
	size int64  // in bits
	kind string
}

// Described returns all that C has in each struct that a file has a typedef for with a name such as `cb_s1`, where of is
// `cb_s`, by the number behind that: a text without a line end or a tab, for Differs. align begins the name of an array
// that has as many elements as the place of the struct is a multiple of. ir is what clang makes of the file, and renamings
// what Renamings returns for it, where a macro may have given a field another name.
func Described(ir string, renamings string, of string, align string) map[string]string {
	w := writer{facts: readFacts(ir)}
	parts, places := map[string][]partInC{}, map[string]string{}
	for _, n := range w.facts.nodes {
		if n.fields["tag"] != "DW_TAG_typedef" || w.facts.inFunction(n) {
			continue
		}
		if number, is := strings.CutPrefix(n.fields["name"], of); is {
			kind, inner := w.kindInC(n.ref("baseType"))
			parts[number] = []partInC{{size: w.facts.at(inner).bits("size"), kind: kind}}
			parts[number] = append(parts[number], w.partsInC(inner, "", 0, map[int]int{})...)
		} else if number, is := strings.CutPrefix(n.fields["name"], align); is {
			places[number], _ = w.lengths(w.facts.at(w.plain(n.ref("baseType"), true)))
		}
	}
	found := map[string]string{}
	for _, number := range keys(parts) {
		var b strings.Builder
		b.WriteString(places[number])
		for _, p := range parts[number] {
			b.WriteString(";" + p.path + " " + strconv.FormatInt(p.at, 10) + " " + strconv.FormatInt(p.size, 10) + " " + p.kind)
		}
		found[number] = b.String() + "|" + strings.Join(renamed(parts[number], renamings), ",")
	}
	return found
}

// partsInC returns the fields of a struct or a union, each before those that are in it. seen numbers the structs and the
// unions that were met before: the fields of one stand there once.
func (w *writer) partsInC(id int, path string, base int64, seen map[int]int) []partInC {
	parts := []partInC{}
	for _, m := range w.members(w.facts.at(id)) {
		kind, inner := w.kindInC(m.ref("baseType"))
		name := m.fields["name"]
		if name == "" {
			name = "(" + kind + ")"
		}
		if m.has("DIFlagBitField") {
			kind += " in bits"
		}
		p := partInC{path: path + "." + name, at: base + m.bits("offset"), size: m.bits("size"), kind: kind}
		if number, is := seen[inner]; is && inner != none {
			p.kind += " like " + strconv.Itoa(number)
			parts = append(parts, p)
			continue
		}
		parts = append(parts, p)
		if inner != none {
			seen[inner] = len(seen)
			parts = append(parts, w.partsInC(inner, p.path, p.at, seen)...)
		}
	}
	return parts
}

// kindInC says what C has in a type, but for the names, and returns the struct or the union in it, where it is one or an
// array of them. What a pointer leads to does not lie in the struct.
func (w *writer) kindInC(id int) (string, int) {
	id = w.plain(id, true)
	n := w.facts.at(id)
	switch tag := n.fields["tag"]; tag {
	case "DW_TAG_array_type":
		text := ""
		if n.has("DIFlagVector") {
			text = "vector "
		}
		for _, part := range w.facts.at(n.ref("elements")).parts {
			text += "[" + w.facts.at(part).fields["count"] + "]"
		}
		kind, inner := w.kindInC(n.ref("baseType"))
		return text + kind, inner
	case "DW_TAG_volatile_type", "DW_TAG_enumeration_type":
		return w.kindInC(n.ref("baseType"))
	case "DW_TAG_atomic_type":
		kind, inner := w.kindInC(n.ref("baseType"))
		return "atomic " + kind, inner
	case "DW_TAG_structure_type", "DW_TAG_union_type":
		return strings.TrimSuffix(strings.TrimPrefix(tag, "DW_TAG_"), "_type"), id
	}
	if n.kind != "DIBasicType" {
		return strings.TrimPrefix(n.fields["tag"], "DW_TAG_"), none
	}
	kind := strings.TrimPrefix(n.fields["encoding"], "DW_ATE_") + " " + n.fields["size"]
	if n.bits("size") > 64 {
		kind += " " + n.fields["name"] // `long double` and `__float128` have 128 bits each
	}
	return kind, none
}

// Renamings returns the lines of a text with a `#define` on each that let one name stand for another one alone.
func Renamings(macros string) string {
	var b strings.Builder
	for _, line := range strings.Split(macros, "\n") {
		words := strings.Fields(line)
		if len(words) == 3 && words[0] == "#define" && words[1] != words[2] && isNameInC(words[1]) && isNameInC(words[2]) {
			b.WriteString(strings.Join(words, " ") + "\n")
		}
	}
	return b.String()
}

// isNameInC reports whether a word can be a name in C, where a keyword is one for a macro.
func isNameInC(word string) bool {
	for i := range len(word) {
		if b := word[i]; b < 0x80 && b != '$' && b != '_' && (b|0x20 < 'a' || b|0x20 > 'z') && (i == 0 || b < '0' || b > '9') {
			return false
		}
	}
	return word != ""
}

// renamed returns the names that a macro turns into that of a field: `key=name` for `#define key name`.
func renamed(parts []partInC, renamings string) []string {
	from := map[string][]string{} // the macros that stand for a name, by that name
	for _, line := range strings.Split(renamings, "\n") {
		if words := strings.Fields(line); len(words) == 3 {
			from[words[2]] = append(from[words[2]], words[1])
		}
	}
	found, done := []string{}, map[string]bool{}
	for _, p := range parts {
		field := lastOf(p.path)
		if done[field] {
			continue
		}
		done[field] = true
		known, names := map[string]bool{field: true}, []string{field}
		for i := 0; i < len(names); i++ {
			for _, macro := range from[names[i]] {
				if !known[macro] {
					known[macro] = true
					names = append(names, macro)
					found = append(found, macro+"="+field)
				}
			}
		}
	}
	return found
}

func lastOf(path string) string { return path[strings.LastIndexByte(path, '.')+1:] }

// named returns the names that lead to a field in C: what has no name in the struct is left out.
func (p partInC) named() string {
	names := []string{}
	for _, name := range strings.Split(p.path, ".") {
		if name != "" && name[0] != '(' {
			names = append(names, name)
		}
	}
	return strings.Join(names, ".")
}

func (p partInC) hasName() bool {
	name := lastOf(p.path)
	return name != "" && name[0] != '('
}

// description is what Described wrote of a struct.
type description struct {
	align   string // of how many bytes its place is a multiple
	parts   []partInC
	renamed map[string]bool
	named   map[string]partInC
}

func describedBy(text string) description {
	whole, renamed, _ := strings.Cut(text, "|")
	lines := strings.Split(whole, ";")
	d := description{align: strings.Trim(lines[0], "[]"), parts: []partInC{}, renamed: map[string]bool{}, named: map[string]partInC{}}
	for _, line := range lines[1:] {
		words := strings.SplitN(line, " ", 4)
		at, _ := strconv.ParseInt(words[1], 10, 64)
		size, _ := strconv.ParseInt(words[2], 10, 64)
		p := partInC{path: words[0], at: at, size: size, kind: words[3]}
		d.parts = append(d.parts, p)
		if p.hasName() {
			d.named[p.named()] = p
		}
	}
	for _, name := range strings.Split(renamed, ",") {
		d.renamed[name] = true
	}
	return d
}

// Differs says in what a struct is another one in a second file, given what Described returns for each of them, and
// returns nothing where it is the same. A field may have another name there, where a macro has given it that.
func Differs(alone string, there string) string {
	one, other := describedBy(alone), describedBy(there)
	to := map[string]string{"": ""} // where the fields before one are there, by their paths
	at := 0
	for at < len(one.parts) && at < len(other.parts) && one.same(one.parts[at], other, other.parts[at], to) {
		at++
	}
	if at == len(one.parts) && at == len(other.parts) {
		if one.align == other.align {
			return ""
		}
		if other.align == "1" {
			return "it may lie at any byte there, not only at a multiple of " + one.align
		}
		return "it lies at a multiple of " + other.align + " bytes there, not of " + one.align
	}
	for _, p := range one.parts[at:] {
		q, is := other.named[p.named()]
		if in, known := to[strings.TrimSuffix(p.path, "."+lastOf(p.path))]; !is && known {
			// What it lies in may have another name there.
			q, is = other.named[partInC{path: in + "." + lastOf(p.path)}.named()]
		}
		switch name := "`" + p.named() + "`"; {
		case !p.hasName():
		case !is:
			return "it has no field " + name + " there"
		case p.at != q.at:
			inBytes := p.at%8 == 0 && q.at%8 == 0
			return "its field " + name + " is at " + placeInBits(q.at, inBytes) + " there, not at " + placeInBits(p.at, inBytes)
		case p.size != q.size:
			return "its field " + name + " has " + sizeInBits(q.size) + " there, not " + sizeInBits(p.size)
		case p.kind != q.kind:
			return "its field " + name + " is of another type there"
		}
	}
	for _, q := range other.parts[at:] {
		if _, is := one.named[q.named()]; !is && q.hasName() {
			return "it has a field `" + q.named() + "` there as well"
		}
	}
	if len(one.parts) > 0 && len(other.parts) > 0 && one.parts[0].size != other.parts[0].size {
		return "it has " + sizeInBits(other.parts[0].size) + " there, not " + sizeInBits(one.parts[0].size)
	}
	if at < len(one.parts) && at < len(other.parts) && one.parts[at].hasName() && other.parts[at].hasName() {
		return "its fields are in another order there" // those of a union, which begin at one place
	}
	return "what lies in it without a name is something else there"
}

// same reports whether a field is another one that has its position in the other file.
func (d description) same(p partInC, other description, q partInC, to map[string]string) bool {
	if p.at != q.at || p.size != q.size || p.kind != q.kind {
		return false
	}
	if p.path == "" || q.path == "" {
		return p.path == q.path
	}
	name, there := lastOf(p.path), lastOf(q.path)
	if in, is := to[strings.TrimSuffix(p.path, "."+name)]; !is || in != strings.TrimSuffix(q.path, "."+there) {
		return false
	}
	to[p.path] = q.path
	if name == there {
		return true
	}
	// A macro has given it the other name. Neither of the two stands for another field in the file that has it.
	_, taken := d.named[strings.TrimSuffix(p.named(), name)+there]
	_, takenThere := other.named[strings.TrimSuffix(q.named(), there)+name]
	return other.renamed[name+"="+there] && !taken && !takenThere
}

func placeInBits(at int64, inBytes bool) string {
	if !inBytes {
		return "bit " + strconv.FormatInt(at, 10)
	}
	return "byte " + strconv.FormatInt(at/8, 10)
}

func sizeInBits(size int64) string {
	switch {
	case size == 1:
		return "1 bit"
	case size == 8:
		return "1 byte"
	case size%8 != 0:
		return strconv.FormatInt(size, 10) + " bits"
	}
	return strconv.FormatInt(size/8, 10) + " bytes"
}
