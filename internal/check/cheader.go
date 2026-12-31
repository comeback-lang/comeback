package check

import (
	"strconv"
	"strings"

	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/types"
)

// ---- Headers of C
//
// The declarations of a header of C are a package that cb wrote (see package header), whose names are those
// of C and can all be used, whatever letter they start with. What the header has besides, and why a program
// cannot use it, stands beside the package.

// nameInC returns the name under which a package declares one that the program writes: it is another in a
// header that has a name such as `int32` for something of its own.
func (c *checker) nameInC(pkg int32, name string) string {
	for _, r := range c.info.Packages[pkg].Of.Renamed {
		if r.Name == name {
			return r.To
		}
	}
	return name
}

// writtenFor returns the name that a program writes for one that a package declares, the other way round.
func (c *checker) writtenFor(pkg int32, name string) string {
	for _, r := range c.info.Packages[pkg].Of.Renamed {
		if r.To == name {
			return r.Name
		}
	}
	return name
}

// WrongLayouts compares the structs that the program has of headers of C with what clang said about them:
// their size, the number that their place is a multiple of, and where each field is. It returns the
// differences, each of which is a mistake of cb: C and the program would write to different places.
func (info Info) WrongLayouts() []string {
	T := info.Types
	wrong := []string{}
	for x := range types.Type(T.NumTypes()) {
		if T.Kind(x) != types.KindNamed || T.Package(x) < 0 || int(T.Package(x)) >= len(info.Packages) {
			continue
		}
		for _, l := range info.Packages[T.Package(x)].Of.Layouts {
			if l.Name != T.Name(x) {
				continue
			}
			differs := func(what string, here int64, inC int64) {
				if here != inC {
					wrong = append(wrong, "`"+l.Name+"` has "+what+" "+strconv.FormatInt(here, 10)+", and in C "+strconv.FormatInt(inC, 10))
				}
			}
			differs("a size of", T.Size(x, info.Layout), l.Size)
			differs("an alignment of", T.Align(x, info.Layout), l.Align)
			for _, f := range l.Fields {
				at := int64(-1)
				for i := range T.NumFields(x) {
					if T.Field(x, i).Name == f.Name {
						at = T.Offset(x, i, info.Layout)
					}
				}
				differs("the field `"+f.Name+"` at", at, f.At)
			}
		}
	}
	return wrong
}

// notInHeader reports `lib.name` for a name that the header does not have, or that a program cannot use.
func (c *checker) notInHeader(node int32, q int32) {
	n := c.tree.Node(node)
	o := c.info.Objects[q]
	p := c.info.Packages[o.Imported]
	name := c.tree.Name(n.B)
	if c.refusedInHeader(n.B, o.Imported, name) {
		return
	}
	for _, text := range p.Of.Rest {
		if strings.Contains(text, "extern func "+name+"(") {
			// The header has it, and no program can call it, which is reported (see externReserved).
			return
		}
	}
	d := diag.Diagnostic{
		Code:    diag.NotInPackage,
		Message: "the header `" + p.Header + "` has no `" + name + "`",
		Primary: diag.Label{Span: c.span(n.B), Text: "nothing in the header has this name, nor in those that it includes"},
	}
	for _, packed := range p.Of.Packed {
		if strings.TrimRight(packed, "_") != name {
			continue // with a `_`, since the program asks for the name
		}
		d.Primary.Text = "no program writes this name"
		d.Notes = []string{"`" + o.Name + "." + name + "` is how a message calls the type of a field that C has at any address, as in a packed struct"}
		d.Help = []string{"give a function the value itself, which `Get` reads and `Set` writes, or lend it the struct that has the field"}
		c.report(d)
		return
	}
	near := []string{}
	for _, candidate := range p.Of.Scan.Near() {
		if candidate != name {
			near = append(near, candidate)
		}
	}
	for _, kind := range []string{"struct", "union", "enum"} {
		for _, candidate := range near {
			if candidate == kind+"_"+name {
				d.Primary.Text = "C writes `" + kind + " " + name + "`, and has nothing that is called `" + name + "` alone"
				d.Fixes = append(d.Fixes, diag.Fix{Span: c.span(n.B), Replacement: candidate, Text: "write the kind before the name"})
			}
		}
	}
	if len(d.Fixes) == 0 {
		if similar, found := closest(name, near); found {
			d.Fixes = []diag.Fix{{Span: c.span(n.B), Replacement: similar, Text: "the header has `" + similar + "`, a similar name", Choice: true}}
		} else {
			d.Notes = []string{"a name of C is written as C writes it, and that of a struct, a union or an enum with its kind before it, as in `" + o.Name + ".struct_tm` for `struct tm`"}
		}
	}
	c.report(d)
}

// refusedInHeader reports a name of a header that a program cannot use, or a field of a struct, `struct_tm.x`,
// and returns whether it did. at is the node of the name, and before what has to be done first.
func (c *checker) refusedInHeader(at int32, pkg int32, name string, before ...string) bool {
	for _, r := range c.info.Packages[pkg].Of.Refused {
		if r.Name != name {
			continue
		}
		help := before
		help = append(help, r.Help...)
		c.report(diag.Diagnostic{
			Code:    diag.HeaderName,
			Message: r.Message,
			Primary: diag.Label{Span: c.span(at), Text: r.Label},
			Notes:   r.Notes,
			Help:    help,
		})
		return true
	}
	return false
}

// ofHeader returns the package of the header that declares a type, and -1 for every other type.
func (c *checker) ofHeader(t types.Type) int32 {
	T := &c.info.Types
	if t == types.Invalid || T.Kind(t) != types.KindNamed {
		return -1
	}
	if pkg := T.Package(t); pkg >= 0 && int(pkg) < len(c.info.Packages) && c.info.Packages[pkg].Header != "" {
		return pkg
	}
	return -1
}

// fieldOfHeader reports a field that a struct has in C and a program cannot select, and returns whether it
// did. at is the node of the name, and of that of the value, which is 0 in a
// composite literal.
func (c *checker) fieldOfHeader(at int32, t types.Type, name string, of int32) bool {
	before := []string{}
	if value := c.packedValue(t); of != 0 && c.ofHeader(value) >= 0 {
		before = []string{"read the value into a variable first: `u := " + c.packedAs(of) + ".Get()`"}
		t = value
	}
	pkg := c.ofHeader(t)
	return pkg >= 0 && c.refusedInHeader(at, pkg, c.info.Types.Name(t)+"."+name, before...)
}

// opaque returns why a program has no value of a type of C, or nothing for a type that it can have one of.
func (c *checker) opaque(t types.Type) string {
	pkg := c.ofHeader(t)
	if pkg < 0 {
		return ""
	}
	for _, o := range c.info.Packages[pkg].Of.Opaque {
		if o.Name == c.info.Types.Name(t) {
			return o.Why
		}
	}
	return ""
}

// pointerInC returns the type of a pointer to a type of which only C has a value, as the functions of its header give
// one. written is the name of the type in the program.
func (c *checker) pointerInC(t types.Type, written string) string {
	for _, o := range c.info.Packages[c.ofHeader(t)].Of.Opaque {
		if o.Name == c.info.Types.Name(t) && o.Loose {
			return c.unsafeName() + ".Pointer"
		}
	}
	return c.unsafeName() + ".Ptr[" + written + "]"
}

// unseen returns what a type of C holds that comeback does not see, or nothing for a type all of which it sees.
func (c *checker) unseen(t types.Type) string {
	pkg := c.ofHeader(t)
	if pkg < 0 {
		return ""
	}
	for _, p := range c.info.Packages[pkg].Of.Partial {
		if p.Name == c.info.Types.Name(t) {
			return p.Why
		}
	}
	return ""
}

// notSeen says for a note why two values of a type of C are not compared, which holds more than its fields
// show, or of a type that is declared over one.
func (c *checker) notSeen(t types.Type) string {
	why := c.unseen(t)
	if why == "" {
		why = "it is declared over a type of C that holds more than comeback sees"
	}
	return c.a(t) + " has no `==`: " + why
}

// opaqueArg reports a type of C of which a program has no value where it is given for the type parameter at i
// of d, and returns whether it did. inferred is set where no list says so.
func (c *checker) opaqueArg(node int32, arg types.Type, d genericDecl, i int, inferred bool) bool {
	why := c.opaque(arg)
	if why == "" {
		return false
	}
	name, param, pointer := c.typeName(arg), c.typeName(d.params[i]), c.pointerInC(arg, c.typeName(arg))
	report := diag.Diagnostic{
		Code:    diag.HeaderOpaque,
		Message: "`" + name + "` cannot be given for the type parameter `" + param + "` of `" + d.name + "`",
		Primary: diag.Label{Span: c.span(node), Text: "only C makes a value of type `" + name + "`"},
		Notes:   []string{why, "what is written for every type may make a value of `" + param + "`, copy one, or ask how large it is"},
		Help:    []string{"give the type of the pointer that the library hands out, `" + pointer + "`"},
	}
	if inferred {
		report.Help = []string{"write a function for `" + pointer + "` itself, or one whose type parameter stands for the whole pointer"}
	}
	c.report(report)
	return true
}

// onlyBehind reports a type of C of which a program has no value where one would be made: as the type of a
// variable, a field, an element, a parameter or a literal.
func (c *checker) onlyBehind(node int32, t types.Type, why string) {
	d := diag.Diagnostic{
		Code:    diag.HeaderOpaque,
		Message: "only C makes a value of type `" + c.text(node) + "`",
		Primary: diag.Label{Span: c.span(node), Text: "a program has a raw pointer to one, and no value"},
		Notes:   []string{why},
		Help:    []string{"write the type of the pointer that the library hands out, `" + c.pointerInC(t, c.text(node)) + "`"},
	}
	c.report(d)
}

// valueOfC reports an expression that would copy a value of C behind a raw pointer, or count in values, where
// comeback does not know what one is made of. It returns whether it did.
func (c *checker) valueOfC(node int32, pointer int32, t types.Type) bool {
	why := c.opaque(t)
	if why == "" {
		return false
	}
	c.report(diag.Diagnostic{
		Code:    diag.HeaderOpaque,
		Message: "`" + strings.Join(strings.Fields(c.text(node)), " ") + "` needs to know what a `" + c.typeName(t) + "` is made of, and only C does",
		Primary: diag.Label{Span: c.span(pointer), Text: "this points to a value that only C makes"},
		Notes:   []string{why},
		Help:    []string{"hand the pointer to a function of the library, which knows what is there"},
	})
	return true
}
