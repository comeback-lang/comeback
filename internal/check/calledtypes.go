package check

import (
	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/types"
)

// calledWith gives a message about a type that C does not have the advice for a function that C
// calls. The values go the other way there: C passes the arguments, and it reads the result
// when the function has ended.
func (c *checker) calledWith(d *diag.Diagnostic, t types.Type, result bool) {
	T := &c.info.Types
	u := c.unsafeName()
	at := func(t types.Type) string { return "`" + u + ".Ptr[" + c.typeName(t) + "]`" }
	text := "`" + u + ".Ptr[" + c.cName() + ".char]`"
	k := T.Under(t)
	lives := " that lives on when the function has ended: one in a package variable, say, or behind a pointer that C passes"
	switch {
	case k == types.KindInt || k == types.KindUint || k == types.KindUintptr || k == types.KindFunc || k == types.KindParam:
		// The advice names the type to write, which is the same both ways.
	case k == types.KindString || c.inC(t, "Text"):
		d.Primary.Text = "a string of comeback is bytes with a length, and C " + pick(result, "reads", "passes") + " the address of bytes up to one that is 0"
		if result {
			d.Help = []string{"declare " + text + ", and return `text.Ptr()` of a `" + c.cName() + ".Text`" + lives}
		} else {
			d.Help = []string{"declare " + text + ": " + c.textFromC("p", types.Invalid)}
		}
	case T.HoldsBorrow(t):
		d.Help = []string{"declare the parameters that C passes, and make the view from them in the body"}
		if result {
			d.Primary.Text = "a view refers to values of comeback, and is not handed to C"
			d.Help = []string{"declare the type that C reads there, and return what a field of the view holds"}
		}
	case k == types.KindSlice && !result:
		d.Help = []string{"declare the two parameters that C has for it, " + at(T.Elem(t)) + " and `" + c.cName() + ".size_t`, and read the values through `" + u + ".Slice(p, int(n))`"}
	case k == types.KindSlice:
		d.Help = []string{"declare " + at(T.Elem(t)) + ", and return `" + u + ".SliceData(&xs)` of a slice" + lives}
	case k == types.KindArray && !result:
		d.Help = []string{"declare " + at(T.Elem(t)) + ", and read the values through `" + u + ".Slice(p, n)`"}
	case k == types.KindArray:
		d.Primary.Text = "C returns no array, only the address of one"
		d.Help = []string{"declare " + at(T.Elem(t)) + ", and return `" + u + ".Addr(&a[0])` of an array" + lives}
	case T.IsCell(t):
		c.behindPointer(d, T.CellElem(t), result, lives)
	case k == types.KindStruct:
		c.calledWithStruct(d, t, result, lives)
	case k == types.KindPointer || k == types.KindShared:
		c.behindPointer(d, T.Elem(t), result, lives)
	case k == types.KindOptional || k == types.KindResult:
		d.Help = []string{"declare the type that C " + pick(result, "reads", "passes") + " there, which says so with a value of its own, such as -1 or a null pointer, and " + pick(result, "return that", "check it in the body")}
	case result:
		d.Help = []string{"declare the type that C reads there, and leave a value of comeback where the program finds it: behind a pointer that C passes, say"}
	default:
		d.Help = []string{"C hands a pointer of the program on to the functions that it calls, often one named `data` or `user`: declare that as an `" + u + ".Pointer`, and find the value behind it"}
	}
}

// behindPointer is the advice for a value that crosses by its address.
func (c *checker) behindPointer(d *diag.Diagnostic, t types.Type, result bool, lives string) {
	u := c.unsafeName()
	at := "`" + u + ".Ptr[" + c.typeName(t) + "]`"
	d.Help = []string{"where C passes the address of such a value, declare " + at + ", and use the value as `*p` in an `" + u + "` block"}
	if result {
		d.Help = []string{"where C reads the address of such a value, declare " + at + ", and return that of a value" + lives}
	}
}

// calledWithStruct words a message about a struct that C does not pass by value for a function
// that C calls. What structForC says of the type itself stays.
func (c *checker) calledWithStruct(d *diag.Diagnostic, t types.Type, result bool, lives string) {
	T := &c.info.Types
	own := d.Help[:0:0]
	switch {
	case c.at >= 0 && c.info.Packages[c.at].Header != "":
		return
	case !T.IsCopy(t) && c.fieldsOfC(t):
		plain := "declare a struct with the same fields and without the method for what C " + pick(result, "reads", "passes")
		d.Notes = []string{"a value of a type with a cleanup method is never copied, and the method runs where its owner dies; C knows nothing of either"}
		if result {
			d.Primary.Text = "a value of this type is cleaned up by its owner, and C takes plain fields"
			own = append(own, plain+", and return that")
		} else {
			d.Primary.Text = "a value of this type has one owner, and C passes a copy"
			own = append(own, plain+", and where the function takes the value over, make the `"+c.typeName(t)+"` from it in the body")
		}
	default:
		d.Notes = []string{"C passes a struct by value to a function, and reads one from it, where it has the same struct: each field is a type of package `c`, a raw pointer, a `bool`, a number whose width its name fixes, an array of these, or such a struct"}
		if len(d.Help) > 1 {
			// What the field is to be declared with.
			own = append(own, d.Help[0])
		}
	}
	c.behindPointer(d, t, result, lives)
	for _, how := range d.Help {
		own = append(own, how)
	}
	d.Help = own
}

// fieldsOfC reports whether each field of a struct has a type of C.
func (c *checker) fieldsOfC(t types.Type) bool {
	_, of := c.fieldNotOfC(t)
	return of == types.Invalid && c.info.Types.Count(c.info.Types.Underlying(t)) > 0
}
