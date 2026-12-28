package header

import (
	"strconv"
	"strings"
)

// The IR says how large a type is, and not of how many bytes the place of a value is a multiple. For a number
// or a pointer that is its size. For a struct it depends on words that the IR leaves out: `packed`, `aligned`,
// `#pragma pack`, a field that is `_Atomic`. So clang is asked once more, for each struct and each union that
// the program gets. What it answers comes with a pointer to the type, which says in the IR what was asked.

// Placed returns the types of which Write has to know that, as C names them, behind the lines that they need. ir is
// what clang made of the asking file without them.
func Placed(names []Name, ir string, refused map[int]bool, s Scan, label string) []string {
	w := write(names, ir, refused, s, label)
	said := w.namesInC()
	types := []string{}
	for _, id := range w.whole {
		if said[id] == "" {
			continue
		}
		types = append(types, said[id])
		if itself := w.itselfInC(id); itself != "" && w.leastOf(id) > 0 {
			types = append(types, itself)
		}
	}
	list := []string{}
	undone := map[string]bool{}
	for _, t := range types {
		for _, word := range wordsOf(t) {
			// The header may have a macro of the same name, behind the type.
			if _, isMacro := s.macros[word]; isMacro && !undone[word] {
				undone[word] = true
				list = append(list, "#undef "+word)
			}
		}
	}
	list = append(list, types...)
	return list
}

// itselfInC returns how C names a type through a typedef for a pointer to it, or for an array of it, as `at` in
// `typedef struct { int a, b; } pair __attribute__((aligned(8))), *at;`: without what another typedef asks for.
func (w *writer) itselfInC(id int) string {
	for _, n := range w.facts.nodes {
		if n.fields["tag"] != "DW_TAG_typedef" || w.facts.inFunction(n) {
			continue
		}
		way, to := "(*("+n.fields["name"]+" *)0)", n.ref("baseType")
		for steps := 0; ; {
			to = w.plain(to, false)
			under := w.facts.at(to)
			if to == id && steps > 0 {
				return "__typeof__(" + way + ")"
			}
			tag := under.fields["tag"]
			if tag == "DW_TAG_pointer_type" {
				way = "(*" + way + ")"
				steps++
			} else if tag == "DW_TAG_array_type" {
				way += strings.Repeat("[0]", len(w.facts.at(under.ref("elements")).parts))
				steps++
			} else if tag != "DW_TAG_typedef" || w.plain(under.ref("baseType"), false) == id {
				break
			}
			to = under.ref("baseType")
		}
	}
	return ""
}

// answers reads of how many bytes the place of each type is a multiple. The name of a struct may be a typedef that asks
// for another place than the struct itself has: `asked` is then what holds for that name, and `own` for the struct.
func (w *writer) answers() {
	for _, name := range keys(w.facts.globals) {
		number, is := strings.CutPrefix(name, ours+"t")
		if !is {
			continue
		}
		bytes, err := strconv.ParseInt(w.facts.globals[ours+"k"+number].value, 10, 64)
		id := w.plain(w.typeBehind(name), true)
		for size := w.size(id); bytes > 1 && size%bytes != 0; {
			// Every typedef that names the struct asks for a higher place than the struct has. The size of a type is
			// always a multiple of its own one.
			bytes /= 2
		}
		if err != nil || bytes <= 0 {
			continue
		}
		if w.plain(w.typeBehind(name), false) == id {
			w.own[id] = bytes
		} else {
			w.asked[id] = max(w.asked[id], bytes)
		}
	}
	for id := range w.facts.nodes {
		if w.asked[id] == 0 && w.own[id] > 0 {
			w.asked[id] = w.own[id]
		}
	}
}

// namesInC returns how C names each struct and each union with fields: by its tag, by a typedef, or by the way
// to a field that has the type.
func (w *writer) namesInC() map[int]string {
	said := map[int]string{}
	for id, n := range w.facts.nodes {
		if kind := kindOf(n); kind != "" && n.fields["name"] != "" && !w.facts.inFunction(n) {
			said[id] = kind + " " + n.fields["name"]
		}
	}
	// A typedef may ask for a place of its own, which is not that of the type. Where each one does, the one that
	// asks for least comes next to it, and what another one names stands behind a pointer only (see typeNamed).
	least := map[int]int64{}
	for id, n := range w.facts.nodes {
		if n.fields["tag"] != "DW_TAG_typedef" || w.facts.inFunction(n) {
			continue
		}
		under, asked := w.plain(id, true), w.placed(id)
		if kindOf(w.facts.at(under)) == "" || w.facts.at(under).fields["name"] != "" {
			continue
		}
		if known, is := least[under]; !is || asked < known {
			said[under], least[under] = n.fields["name"], asked
		}
	}
	for again := true; again; {
		again = false
		for id, n := range w.facts.nodes {
			if kindOf(n) != "" && said[id] != "" {
				again = w.fieldsInC(n, "(("+said[id]+" *)0)->", said) || again
			}
		}
	}
	return said
}

// fieldsInC names the types of the fields that have no other name, and reports whether there was one. way leads
// to a field.
func (w *writer) fieldsInC(n node, way string, said map[int]string) bool {
	found := false
	for _, m := range w.members(n) {
		field, id := m.fields["name"], m.ref("baseType")
		if field == "" {
			// Its fields are those of the struct around it.
			if under := w.facts.at(w.plain(id, true)); kindOf(under) != "" {
				found = w.fieldsInC(under, way, said) || found
			}
			continue
		}
		text := way + field
		for kindOf(w.facts.at(id)) == "" && w.facts.at(id).kind != "?" {
			under := w.facts.at(id)
			switch under.fields["tag"] {
			case "DW_TAG_array_type":
				text += strings.Repeat("[0]", len(w.facts.at(under.ref("elements")).parts))
			case "DW_TAG_pointer_type":
				text = "(*" + text + ")"
			}
			id = under.ref("baseType")
		}
		if under := w.facts.at(id); kindOf(under) != "" && said[id] == "" && !w.facts.inFunction(under) {
			said[id] = "__typeof__(" + text + ")"
			found = true
		}
	}
	return found
}

// kindOf returns the word of C for a struct or a union whose fields the header gives, and nothing for anything
// else.
func kindOf(n node) string {
	switch {
	case n.kind != "DICompositeType" || n.has("DIFlagFwdDecl"):
	case n.fields["tag"] == "DW_TAG_structure_type":
		return "struct"
	case n.fields["tag"] == "DW_TAG_union_type":
		return "union"
	}
	return ""
}
