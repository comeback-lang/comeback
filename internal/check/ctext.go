package check

import (
	"strings"

	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/syntax"
	"github.com/comeback-lang/comeback/internal/types"
)

// ---- Strings on their way to C and back: what a message says to write

// cName returns the name the file being checked knows package `c` by.
func (c *checker) cName() string {
	for i, p := range c.info.Packages {
		if p.Path == "c" {
			if shown := c.info.Types.Packages(); i < len(shown) {
				return shown[i]
			}
		}
	}
	return "c"
}

// inC reports whether a type is the one that package `c` declares with this name in its file.
func (c *checker) inC(t types.Type, name string) bool {
	pkg := c.info.Types.Package(t)
	return pkg >= 0 && c.info.Packages[pkg].Path == "c" && c.info.Types.String(t) == c.cName()+"."+name
}

// pointsAtText reports whether a type is a raw pointer to a character of C, which is what C has
// for a text.
func (c *checker) pointsAtText(t types.Type) bool {
	T := &c.info.Types
	return T.IsRawTyped(t) && T.OfC(T.Elem(T.Underlying(t))) == types.CChar
}

// isChar reports whether a type is `c.char` itself, and none that is declared over it or beside it.
func (c *checker) isChar(t types.Type) bool {
	return c.typeName(t) == c.cName()+".char"
}

// textForC says what a program writes for a parameter of C that is a text. s is the string, as it
// is written or as a name for it, and t its type.
func (c *checker) textForC(s string, t types.Type) string {
	if t != types.String && !c.info.Types.IsUntyped(t) {
		s = "string(" + s + ")"
	}
	return "`text := " + c.cName() + ".NewText(" + s + ") or { ... }` makes a copy that ends in a zero byte, and `text.Ptr()` is its address"
}

// textFromC says what a program writes to have the string for a text of C. t is the type of the pointer.
func (c *checker) textFromC(p string, t types.Type) string {
	if T := &c.info.Types; t != types.Invalid && !c.isChar(T.Elem(T.Underlying(t))) {
		p = c.unsafeName() + ".Ptr[" + c.cName() + ".char](" + p + ")"
	}
	return "`" + c.cName() + ".String(" + p + ")` copies the text up to its zero byte, and returns a `string?`, which is none where the pointer is null"
}

// bytesForC says how C reads the bytes of a string without a copy.
func (c *checker) bytesForC(s string) string {
	return "a C function that takes a length beside the pointer, as `write` does, can read the bytes of a string where they are: `" + c.unsafeName() + ".StringData(" + s + ")` and `len(" + s + ")`"
}

// textWanted adds, to the report of a value that is given for a raw pointer, what is written for
// a string and for a `c.Text`. It returns true when it had something to say.
func (c *checker) textWanted(d *diag.Diagnostic, node int32, found types.Type, target types.Type) bool {
	T := &c.info.Types
	text := c.tree.Text(node)
	if !T.IsRaw(target) || strings.Contains(text, "\n") {
		return false
	}
	switch {
	case T.IsString(found) && c.pointsAtText(target):
		d.Notes = []string{"a string of comeback is bytes with a length, and C reads up to a byte that is 0"}
		d.Help = []string{c.textForC(text, found), c.bytesForC("s")}
		return true
	case T.IsString(found):
		d.Notes = []string{"a string of comeback is bytes with a length, and a raw pointer is only an address"}
		d.Help = []string{c.bytesForC("s")}
		return true
	case c.inC(found, "Text") && c.pointsAtText(target):
		d.Notes = []string{"a `" + c.typeName(found) + "` owns the bytes that C reads, and frees them; the function of C is given their address"}
		switch c.tree.Node(node).Kind {
		case syntax.NodeIdent, syntax.NodeSelector, syntax.NodeIndex, syntax.NodeCall, syntax.NodeParen:
		default:
			text = "(" + text + ")"
		}
		text += ".Ptr()"
		if !c.isChar(T.Elem(T.Underlying(target))) {
			text = c.typeName(target) + "(" + text + ")"
		}
		d.Fixes = []diag.Fix{{Span: c.span(node), Replacement: text, Text: "pass the address"}}
		return true
	}
	return false
}

// textConverted adds, to the report of a conversion that does not exist, what is written instead
// of one between a string and what C has for a text.
func (c *checker) textConverted(d *diag.Diagnostic, arg int32, from types.Type, target types.Type) {
	T := &c.info.Types
	text := c.tree.Text(arg)
	if strings.Contains(text, "\n") {
		text = "s"
	}
	switch {
	case T.IsString(from) && c.inC(target, "Text"):
		d.Notes = []string{"the copy that C can read ends at its first zero byte, so a string with a zero byte inside has none, and a function says so"}
		d.Help = []string{c.textForC(text, from)}
	case T.IsString(from) && c.pointsAtText(target):
		d.Notes = []string{"a string of comeback is bytes with a length, and C reads up to a byte that is 0"}
		d.Help = []string{c.textForC(text, from), c.bytesForC("s")}
	case c.pointsAtText(from) && T.IsString(target):
		d.Notes = []string{"nothing says how many bytes lie behind a raw pointer: C ends a text with a zero byte, which has to be looked for"}
		d.Help = []string{c.textFromC(text, from)}
	}
}

// fixedInC has what a program writes for the types of C whose width their name fixes, and for that of C
// for truth, which package `c` does not repeat.
var fixedInC = map[string]string{
	"int8_t": "int8", "int16_t": "int16", "int32_t": "int32", "int64_t": "int64",
	"uint8_t": "uint8", "uint16_t": "uint16", "uint32_t": "uint32", "uint64_t": "uint64",
	"float32_t": "float32", "float64_t": "float64", "bool": "uint8", "_Bool": "uint8",
}

// exportedByC reports whether package `c` exports a name, or one that a program used to cgo looks for
// there. The package need not be a part of the program.
func (c *checker) exportedByC(name string) bool {
	for _, t := range c.on.CTypes() {
		if t.Name == name {
			return true
		}
	}
	switch name {
	case "Errno", "Func", "String", "NewText", "Text", "ZeroByte", "CString", "GoString", "GoStringN", "GoBytes":
		return true
	}
	return fixedInC[name] != "" && name != "bool"
}

// behindDot returns the name behind the dot that follows a place in the source.
func (c *checker) behindDot(at source.Span) string {
	text := c.tree.File.Text
	start := min(int(at.End)+1, len(text))
	end := start
	for end < len(text) && (text[end] == '_' || text[end] >= '0' && text[end] <= '9' || text[end] >= 'a' && text[end] <= 'z' || text[end] >= 'A' && text[end] <= 'Z') {
		end++
	}
	return text[start:end]
}

// notInC says more about a name that package `c` does not have: what is written instead of the
// helpers that cgo has for strings and of the types that comeback has itself. It returns true when it
// had something to say. at is the name as it is written, and whole the name with the package before it.
func (c *checker) notInC(d *diag.Diagnostic, name string, at source.Span, whole source.Span) bool {
	own := c.cName()
	switch name {
	case "CString":
		d.Fixes = []diag.Fix{}
		d.Notes = []string{"what `" + own + ".NewText` returns is a value of comeback, which frees the copy by itself"}
		d.Help = []string{c.textForC("s", types.String)}
		return true
	case "GoString":
		d.Help = []string{c.textFromC("p", types.Invalid)}
		return true
	case "GoStringN", "GoBytes":
		window := c.unsafeName() + ".Slice(p, n)"
		d.Help = []string{"`" + window + "` is a window over `n` elements at `p`, and " + pick(name == "GoBytes", "`clone("+window+")` a copy of them", "`string("+window+")` copies them into a string")}
		return true
	}
	if name == "unsigned" || name == "signed" {
		word := pick(name == "signed", "int", "uint")
		d.Notes = []string{"`" + name + "` alone is `" + name + " int` in C, which is `" + own + "." + word + "` here"}
		d.Fixes = []diag.Fix{{Span: at, Replacement: word, Text: "write `" + own + "." + word + "`"}}
		return true
	}
	if own := fixedInC[name]; own != "" {
		if own == "uint8" && name != "uint8_t" {
			d.Notes = []string{"C has one byte for a `bool`, which a number of comeback holds: 0 is false, and any other is true"}
			d.Help = []string{"write `uint8` in the signature of the function, pass 1 or 0, and compare what comes back with 0"}
			return true
		}
		d.Notes = []string{"the types of C whose width their name fixes are types of comeback, under its own names"}
		d.Fixes = []diag.Fix{{Span: source.Span{Start: whole.Start, End: at.End}, Replacement: own, Text: "write `" + own + "`"}}
		return true
	}
	return false
}

// functionOfC adds to the report of a name that package `c` does not have, and nothing like it, that the
// functions of C are not found there. It returns true when it had something to say. at is the name as it
// is written.
func (c *checker) functionOfC(d *diag.Diagnostic, name string, at source.Span) bool {
	own := c.cName()
	if types.Exported(name) || !strings.HasPrefix(c.tree.File.Text[at.End:], "(") {
		return false
	}
	d.Notes = []string{"package `" + own + "` has the types of the language C, and none of the functions that a C library has"}
	d.Help = []string{"declare the function with the types that its C header gives it, `extern func " + name + "(...)`, and call it as `" + name + "(...)` in an `unsafe` block"}
	return true
}
