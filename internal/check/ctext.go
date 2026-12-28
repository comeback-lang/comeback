package check

import (
	"strings"

	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/source"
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

// textForC says what a program writes for a parameter of C that is a text. s is the string, as it
// is written or as a name for it.
func (c *checker) textForC(s string) string {
	return "`text := " + c.cName() + ".NewText(" + s + ") or { ... }` makes a copy that ends in a zero byte, and `text.Ptr()` is its address"
}

// textFromC says what a program writes to have the string for a text of C.
func (c *checker) textFromC(p string) string {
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
		d.Help = []string{c.textForC(text), c.bytesForC("s")}
		return true
	case T.IsString(found):
		d.Notes = []string{"a string of comeback is bytes with a length, and a raw pointer is only an address"}
		d.Help = []string{c.bytesForC("s")}
		return true
	case c.inC(found, "Text") && c.pointsAtText(target):
		d.Notes = []string{"a `" + c.typeName(found) + "` owns the bytes that C reads, and frees them; the function of C is given their address"}
		end := c.span(node).End
		d.Fixes = []diag.Fix{{Span: source.Span{Start: end, End: end}, Replacement: ".Ptr()", Text: "pass the address"}}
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
		d.Help = []string{c.textForC(text)}
	case T.IsString(from) && c.pointsAtText(target):
		d.Notes = []string{"a string of comeback is bytes with a length, and C reads up to a byte that is 0"}
		d.Help = []string{c.textForC(text), c.bytesForC("s")}
	case c.pointsAtText(from) && T.IsString(target):
		d.Notes = []string{"nothing says how many bytes lie behind a raw pointer: C ends a text with a zero byte, which has to be looked for"}
		d.Help = []string{c.textFromC(text)}
	}
}

// notInC says more about a name that package `c` does not have: what is written instead of the
// helpers that cgo has for strings, and that the functions of C are not found there. It returns
// true when it had something to say. at is the name as it is written.
func (c *checker) notInC(d *diag.Diagnostic, name string, at source.Span) bool {
	own := c.cName()
	switch name {
	case "CString":
		d.Fixes = []diag.Fix{}
		d.Notes = []string{"what `" + own + ".NewText` returns is a value of comeback, which frees the copy by itself"}
		d.Help = []string{c.textForC("s")}
		return true
	case "GoString":
		d.Help = []string{c.textFromC("p")}
		return true
	case "GoStringN", "GoBytes":
		window := c.unsafeName() + ".Slice(p, n)"
		d.Help = []string{"`" + window + "` is a window over `n` elements at `p`, and " + pick(name == "GoBytes", "`clone("+window+")` a copy of them", "`string("+window+")` copies them into a string")}
		return true
	}
	if types.Exported(name) || !strings.HasPrefix(c.tree.File.Text[at.End:], "(") {
		return false
	}
	d.Notes = []string{"package `" + own + "` has the types of the language C, and none of the functions that a C library has"}
	d.Help = []string{"declare the function with the types that its C header gives it, `extern func " + name + "(...)`, and call it as `" + name + "(...)` in an `unsafe` block"}
	return true
}
