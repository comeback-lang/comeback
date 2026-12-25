package check

import (
	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/syntax"
	"github.com/comeback-lang/comeback/internal/types"
)

// This file says where a `view struct` is what the program needs: a struct, or a slice, that is
// given what belongs to somebody else. A value that owns its data has to copy it or to take it
// over, and a parser, a reader or a cursor wants neither.

// taker is the place that takes the value which is being checked, where a view could stand in
// its stead.
type taker struct {
	value int32      // the value, without parentheses around it
	of    types.Type // the struct, or the slice
	field string     // the field of the struct, or "" for an element of the slice
}

// taking runs check while the value goes to a field of a struct or to an element of a slice.
func (c *checker) taking(value int32, of types.Type, field string, check func()) {
	outer := c.taker
	c.taker = taker{value: c.strip(value), of: of, field: field}
	check()
	c.taker = outer
}

// takingAt is taking for an assignment: l is the place that takes the value, a field of a
// variable of the function. Of a parameter the caller would have to know what is kept there,
// so no view is offered for one.
func (c *checker) takingAt(l int32, value int32, root int32, check func()) {
	n := c.tree.Node(c.strip(l))
	if n.Kind != syntax.NodeSelector || root == 0 || c.info.Objects[root].Param || c.info.Objects[root].Func != c.fn {
		check()
		return
	}
	c.taking(value, c.info.TypeOf[c.strip(n.A)], c.tree.Name(n.B), check)
}

// viewWay returns the help that names a view, for the value at node that cannot be stored
// where the program stores it, or none where no view would take it.
func (c *checker) viewWay(node int32) []string {
	T := &c.info.Types
	to := c.taker
	if to.value == 0 || c.strip(node) != to.value || c.fn < 0 {
		return []string{}
	}
	if to.field == "" {
		if T.Kind(to.of) != types.KindSlice || T.Under(T.Elem(to.of)) != types.KindSlice || T.Mentions(to.of) {
			return []string{}
		}
		elem := T.Elem(to.of)
		field := "Items " + c.typeName(elem)
		if T.Kind(elem) == types.KindSlice && T.IsByte(T.Elem(elem)) {
			field = "Bytes []byte"
		}
		return []string{"to keep what refers to the elements where they are, declare a view with one field, `type Part view struct { " + field + " }`, and make a slice of those"}
	}
	name, declared := c.asView(to.of)
	if name == "" {
		return []string{}
	}
	help := "to keep no copy, declare `" + name + "` as a view, `" + declared + "`: its field `" + to.field + "` then refers to what it is given, where that is"
	if c.ownsBeside(to.of, to.field) {
		help += ", and a field that is to own its value is marked `sink`"
	}
	return []string{help}
}

// readingLent reports a place that is only read, returned by a function whose caller may write
// to what it is lent: one with a clause that names parameters with the mode `inout` alone.
func (c *checker) readingLent(value int32, x operand, f Func) {
	action := "the caller of " + f.shown() + " may write to what is returned"
	o := c.info.Objects[x.root]
	if x.root == 0 || !o.ReadOnly || !o.Borrow && !o.Window || o.call != 0 {
		c.frozen(value, x.root, action)
		return
	}
	d := diag.Diagnostic{
		Code:    diag.ReadOnly,
		Message: action + ", but `" + c.text(value) + "` is lent for reading",
		Primary: diag.Label{Span: c.span(value), Text: "nothing is written through this"},
		Notes:   []string{"what is lent `" + c.clauseOf(f) + "` is the place itself, and the caller changes it as this function could: " + c.lentOf(f) + pick(len(c.info.SourceVars(f)) > 1, " have", " has") + " the mode `inout`"},
		Help:    c.forReading(value, x, ""),
	}
	if o.Ident != 0 {
		d.Related = []diag.Label{{Span: c.span(o.Ident), Text: "`" + o.Name + "` " + pick(o.Window, "holds a window", "is a borrow") + " made without `&`, to be read"}}
	} else if o.field != 0 {
		at := c.tree.Node(o.field)
		if decl := c.fieldDecl(c.info.TypeOf[c.strip(at.A)], types.Selection{}, c.tree.Name(at.B)); decl != 0 {
			d.Related = []diag.Label{{Span: c.span(decl), Text: "`" + c.tree.Name(at.B) + "` is declared here, and is lent for reading"}}
		}
	}
	c.report(d)
}

// forReading returns the helps for a place that is only read, which a function is to lend from
// a parameter with the mode `inout`. clause is the clause that the signature lacks, or "".
func (c *checker) forReading(value int32, x operand, clause string) []string {
	T := &c.info.Types
	help := []string{}
	o := c.info.Objects[x.root]
	if o.field == 0 && o.From != 0 && o.Ident != 0 && !c.isBorrow(o.From) {
		if at := c.info.Objects[o.Source]; o.Source != 0 && at.field == 0 && !at.ReadOnly {
			help = append(help, "to lend what the caller may write to, borrow it so, `"+o.Name+" := &"+c.text(o.From)+"`"+pick(clause != "", ", and say in the signature that it is lent, `"+clause+"`", ""))
		}
	}
	if n := c.tree.Node(c.bare(value)); n.Kind == syntax.NodeSelector && c.tree.Node(c.strip(n.A)).Kind == syntax.NodeIdent && T.IsView(c.info.TypeOf[c.strip(n.A)]) && !c.info.Objects[c.info.Ref[c.strip(n.A)]].Param {
		view := c.info.TypeOf[c.strip(n.A)]
		result := c.typeName(view)
		if f := c.info.Funcs[c.fn]; c.nth < len(f.Results) && T.Under(c.info.Objects[f.Results[c.nth]].Type) == types.KindOptional {
			result += "?"
		}
		help = append(help, "what a view borrows is never written, so a view can be lent for reading: declare the result `"+result+"` and return `"+c.text(n.A)+"`")
	} else if T.Under(x.typ) == types.KindSlice || T.Under(x.typ) == types.KindString {
		field := "Items " + c.typeName(x.typ)
		if T.Kind(x.typ) == types.KindSlice && T.IsByte(T.Elem(x.typ)) {
			field = "Bytes []byte"
		} else if T.Under(x.typ) == types.KindString {
			field = "Text " + c.typeName(x.typ)
		}
		help = append(help, "what a view borrows is never written, so it can be lent for reading: return a view with a field for it, `type Part view struct { "+field+" }`")
	}
	return help
}

// clauseForReading returns the clause that a function lacks which returns the place x, where
// the clause alone would not do: the function has only borrowed the place for reading, of a
// parameter with the mode `inout`. Otherwise it returns "".
func (c *checker) clauseForReading(node int32, x operand) string {
	T := &c.info.Types
	if c.fn < 0 || c.returned == 0 || c.returned != c.strip(node) || !c.takesClause(c.fn) || len(c.info.Funcs[c.fn].Results) != 1 {
		return ""
	}
	r := c.info.Objects[c.info.Funcs[c.fn].Results[0]]
	if r.Name != "" || r.Type == types.Invalid || r.Type != x.typ && !(T.Under(r.Type) == types.KindOptional && T.Elem(T.Underlying(r.Type)) == x.typ) {
		return ""
	}
	ways, ok := c.lentWays(x.root)
	if !ok || !c.sealed(x.root, node) {
		return ""
	}
	names, writes := []string{}, false
	for _, p := range c.mayName(c.fn) {
		if through, reached := ways[p]; reached {
			names = append(names, c.info.Objects[p].Name)
			writes = writes || !through && c.info.Objects[p].Mode == types.ModeInout
		}
	}
	if !writes || len(names) < len(ways) {
		return ""
	}
	return "from " + inList(names)
}

// asView returns the name of a struct type that the program could declare as a view, and how
// that is written: one of this package that is no view yet and has no cleanup method. For
// another type both are empty.
func (c *checker) asView(t types.Type) (string, string) {
	T := &c.info.Types
	if T.Kind(t) != types.KindNamed || T.Under(t) != types.KindStruct || T.IsView(t) || T.Package(t) != c.at || T.HasCleanup(t) {
		return "", ""
	}
	spec := T.Decl(t)
	if spec == 0 || c.tree.Node(spec).Kind != syntax.NodeTypeSpec || c.tree.Node(c.tree.Node(spec).B).Kind != syntax.NodeStructType {
		return "", ""
	}
	name := c.tree.Name(c.tree.Node(spec).A)
	return name, "type " + name + pick(c.tree.Node(spec).C != 0, "[...]", "") + " view struct { ... }"
}

// ownsBeside reports whether a struct has a field of a moved type beside the one with the given
// name: declared as a view it would borrow that one too.
func (c *checker) ownsBeside(t types.Type, field string) bool {
	T := &c.info.Types
	for i := 0; i < T.NumFields(t); i++ {
		if f := T.Field(t, i); f.Name != field && !T.IsCopy(f.Type) {
			return true
		}
	}
	return false
}

// pointerField returns the help for `&x` that is given to a field which is a pointer: Go's
// way to refer to a value that somebody else has.
func (c *checker) pointerField(node int32, x operand) []string {
	T := &c.info.Types
	to := c.taker
	if to.value == 0 || c.strip(node) != to.value || to.field == "" || c.fn < 0 {
		return []string{}
	}
	name, declared := c.asView(to.of)
	if name == "" {
		return []string{}
	}
	want := types.Invalid
	for i := 0; i < T.NumFields(to.of); i++ {
		if f := T.Field(to.of, i); f.Name == to.field {
			want = f.Type
		}
	}
	if T.Under(want) == types.KindOptional {
		want = T.Elem(T.Underlying(want))
	}
	if T.Under(want) != types.KindPointer || T.Elem(T.Underlying(want)) != x.typ {
		return []string{}
	}
	place := c.text(c.operandOf(node))
	return []string{"to refer to `" + place + "` where it is, declare `" + name + "` as a view with the field `" + to.field + " " + c.typeName(x.typ) + "`, `" + declared + "`, and give the field `" + place + "` without the `&`"}
}
