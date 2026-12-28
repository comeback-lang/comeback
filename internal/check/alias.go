package check

import (
	"strconv"
	"strings"

	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/syntax"
	"github.com/comeback-lang/comeback/internal/types"
)

// This file checks the other names for types, the aliases, which are declared with `=`.
// A use of an alias means the type that its declaration writes after the `=`, as if it
// were written in place of the name, and everything that is checked where a type is
// written holds there.
//
// Most uses find the alias resolved, and take the type it was resolved to. Two kinds
// read the right side of the declaration again, in place of the name:
//
//   - A use that is met before the alias is resolved, inside a declaration that the
//     alias itself needs. Whether a type may hold what is written there depends on what
//     stands around the use, a pointer or nothing, and not on where the alias is
//     declared.
//   - A use of an alias with type parameters, as `Names[int]` of `type Names[T any] =
//     []T`. The names of the type parameters stand for the type arguments then. What the
//     arguments make of the right side is thereby what the program would get had it
//     written the type itself, down to the marks of a function type.
//
// The declaration itself is read once on its own, with its type parameters for types,
// and that reading reports what is wrong with it. What a reading in place finds is a
// matter of the use, and is reported there.

// foundInPlace is a message on the right side of an alias that is read in place of a use:
// own says that the alias it stands in has no type parameters, so that the message is
// about the declaration alone.
type foundInPlace struct {
	d   diag.Diagnostic
	own bool
}

// aliasUse is a use of an alias with type parameters: what it stands for is checked when
// every type is known (see writtenAliases).
type aliasUse struct {
	node int32
	obj  int32
	typ  types.Type
}

// isAlias reports whether an object is another name for a type, declared with `=`.
func (c *checker) isAlias(obj int32) bool {
	o := c.info.Objects[obj]
	if o.Kind != ObjType || o.spec == 0 {
		return false
	}
	spec := c.tree.Node(o.spec)
	return spec.Kind == syntax.NodeTypeSpec && spec.Flag&syntax.FlagAlias != 0
}

// aliasWith returns what an alias with type parameters stands for with the type
// arguments given, as `[]int` for `Names[int]` with `type Names[T any] = []T`. node is
// the use, and ok says that the arguments could be read.
func (c *checker) aliasWith(node int32, obj int32, given []types.Type, ok bool) types.Type {
	for _, open := range c.reading {
		if open == obj {
			c.aliasOfItself(node, obj)
			return types.Invalid
		}
	}
	c.resolve(obj)
	if c.isDraft[obj] {
		c.inDoubt()
	}
	g := c.info.Objects[obj].generic - 1
	c.typeParams(g)
	declared := c.info.Objects[obj]
	if !ok || declared.state == resolved && declared.Type == types.Invalid || len(given) != len(c.gdecls[g].params) {
		// What is wrong with the declaration was reported there, and a wrong number of
		// type arguments is reported when they are checked.
		return types.Invalid
	}
	return c.aliasInPlace(node, obj, given)
}

// aliasInPlace reads the right side of an alias in place of a use of it: node is the
// use, and given are the type arguments, for an alias with type parameters.
func (c *checker) aliasInPlace(node int32, obj int32, given []types.Type) types.Type {
	t := c.expand(node, obj, given)
	if c.inPlaceOf == 0 && len(given) > 0 && t != types.Invalid && !c.aliasUsed[t] {
		c.aliasUsed[t] = true
		c.aliasUses = append(c.aliasUses, aliasUse{node: node, obj: obj, typ: t})
	}
	c.names(t)
	return t
}

// expand is aliasInPlace without the notes that are taken of a use.
func (c *checker) expand(node int32, obj int32, given []types.Type) types.Type {
	T := &c.info.Types
	key := pick(c.indirect > 0, "*", "=") + strconv.Itoa(int(obj))
	for _, t := range given {
		key += " " + strconv.Itoa(int(t))
	}
	if t, read := c.aliasRead[key]; read {
		return t
	}
	if c.aliasFailed[key] {
		return types.Invalid
	}
	for _, open := range c.reading {
		if open == obj {
			c.aliasOfItself(node, obj)
			return types.Invalid
		}
	}
	spec := c.tree.Node(c.info.Objects[obj].spec)
	first := c.inPlaceOf == 0
	circles, before := c.circles, len(c.aside)
	// The nodes of the right side keep what they mean in the declaration.
	from := spec.A + 1
	meant, named := []types.Type{}, []int32{}
	for n := from; len(given) > 0 && n <= spec.B; n++ {
		meant, named = append(meant, c.info.TypeOf[n]), append(named, c.info.Ref[n])
	}
	use, indirect := c.inPlaceOf, c.indirect
	if first {
		use = node
	}
	s := c.enterPackage(c.info.Objects[obj].Ident)
	c.indirect, c.inPlaceOf = indirect, use
	c.reading = []int32{obj}
	c.reading = append(c.reading, s.reading...)
	c.readFrom = s.readFrom
	if len(given) > 0 {
		c.openArgs(c.info.Objects[obj].generic-1, given)
	}
	c.behind = spec.B
	t := c.constraintExpr(spec.B)
	if len(given) > 0 {
		c.close()
	}
	c.leave(s)
	for i := range meant {
		c.info.TypeOf[from+int32(i)], c.info.Ref[from+int32(i)] = meant[i], named[i]
	}
	if c.doubt {
		// It is read again with the declaration that uses it.
		if first {
			c.aside, c.aliasFailed = []foundInPlace{}, map[string]bool{}
		}
		return t
	}
	told, failed := c.circles > circles, t == types.Invalid || len(c.aside) > before
	found := []diag.Diagnostic{}
	if first {
		for _, f := range c.aside {
			switch {
			case f.own && !told:
				c.heldBack = append(c.heldBack, f.d)
			case !f.own && !c.isSaid(f.d):
				found = append(found, f.d)
			}
		}
		c.aside = []foundInPlace{}
	}
	if first && len(given) > 0 && !told {
		// The aliases that the right side names are no deeper than this lets them be, so
		// the use that the program writes is the one to ask.
		switch declared := c.info.Objects[obj].Type; {
		case failed:
			c.aliasNotFormed(node, obj, given, found)
			told = true
		case T.Parts(t) > types.MaxParts || T.Depth(t) > types.MaxDepth && T.Depth(t) > T.Depth(declared):
			c.aliasTooDeep(node, obj, t)
			failed, told = true, true
		}
	}
	// One without type parameters that is too large is reported by its own reading.
	if failed || first && len(given) == 0 && T.Parts(t) > types.MaxParts {
		if told {
			c.aliasRead[key] = types.Invalid
		} else {
			c.aliasFailed[key] = true
		}
		t = types.Invalid
	} else {
		c.aliasRead[key] = t
	}
	if first {
		c.aliasFailed = map[string]bool{}
	}
	return t
}

// isSaid reports whether a message was given that says the same of the same place: what a
// reading in place finds in a declaration with type parameters is a matter of the use only
// where the declaration is right by itself.
func (c *checker) isSaid(d diag.Diagnostic) bool {
	for _, said := range c.diags {
		if said.Code == d.Code && said.Primary.Span == d.Primary.Span {
			return true
		}
	}
	return false
}

// isRepeated reports whether the message was given before, when a declaration that is read
// again was first read.
func (c *checker) isRepeated(d diag.Diagnostic) bool {
	for _, said := range c.diags {
		if said.Code == d.Code && said.Primary.Span == d.Primary.Span && said.Message == d.Message {
			return true
		}
	}
	return false
}

// tellHeldBack reports what readings in place found in the declarations of aliases without
// type parameters and what no message says of that place. The own reading of such a
// declaration finds the same as a rule. It does not where the first one changed what it
// meets: a constant whose value needs itself through the alias has no value from then on,
// and a name that a package does not have is refused once.
func (c *checker) tellHeldBack() {
	for _, d := range c.heldBack {
		said := false
		for _, other := range c.diags {
			said = said || other.Primary.Span == d.Primary.Span
		}
		if !said {
			c.diags = append(c.diags, d)
		}
	}
	c.heldBack = []diag.Diagnostic{}
}

// openArgs opens a scope in which the names of the type parameters of an alias stand
// for the type arguments that a use gives it.
func (c *checker) openArgs(g int32, given []types.Type) {
	c.open()
	for i, obj := range c.gdecls[g].objs {
		o := c.info.Objects[obj]
		o.Type, o.arg = given[i], true
		at := c.add(o)
		// A name that the list declares twice was reported when the list was read.
		if _, twice := c.scopes[c.current].names[o.Name]; !twice && o.Name != "_" {
			c.scopes[c.current].names[o.Name] = at
		}
	}
}

// argInPlace sees to the declared types that a type argument holds in place, where the
// right side of an alias names the type parameter it is given for: the argument was read
// with nothing asked of them, and here it may be a part of the type that is being
// declared. It reports whether the type can stand there.
func (c *checker) argInPlace(t types.Type) bool {
	if t == types.Invalid {
		return false
	}
	return c.indirect > 0 || c.partsInPlace(t, map[types.Type]bool{})
}

// partsInPlace is argInPlace for a type and what it holds: seen has the types that were
// looked at.
func (c *checker) partsInPlace(t types.Type, seen map[types.Type]bool) bool {
	T := &c.info.Types
	if seen[t] {
		return true
	}
	seen[t] = true
	parts := []types.Type{}
	switch T.Kind(t) {
	case types.KindNamed:
		spec := T.Decl(t)
		if spec == 0 {
			return true
		}
		obj := c.info.Ref[c.tree.Node(spec).A]
		if obj == 0 {
			return true
		}
		if c.aroundList(obj) {
			return true // the list of an alias asks nothing of it yet
		}
		if c.info.Objects[obj].state == resolving {
			c.recursive(c.inPlaceOf, obj)
			return false
		}
		c.resolve(obj)
		return c.info.Objects[obj].Type != types.Invalid
	case types.KindArray, types.KindOptional:
		parts = append(parts, T.Elem(t))
	case types.KindResult:
		parts = append(parts, T.Value(t), T.Err(t))
	case types.KindTuple:
		for i := 0; i < T.Count(t); i++ {
			parts = append(parts, T.At(t, i))
		}
	case types.KindStruct:
		for i := 0; i < T.NumFields(t); i++ {
			parts = append(parts, T.Field(t, i).Type)
		}
	case types.KindInterface:
		for i := 0; i < T.NumMembers(t); i++ {
			parts = append(parts, T.Member(t, i))
		}
	}
	for _, part := range parts {
		if part != types.Invalid && !c.partsInPlace(part, seen) {
			return false
		}
	}
	return true
}

// recursiveByAlias is recursive for a circle that is met while the right side of an
// alias is read in place of a use: the circle is reported at the use, as if what the
// alias stands for were written there.
func (c *checker) recursiveByAlias(obj int32) {
	c.circles++
	at, file := c.inPlaceOf, c.file
	c.from(at)
	c.inPlaceOf = 0
	before := c.diags
	c.diags = []diag.Diagnostic{}
	c.recursive(at, obj)
	found := c.diags
	c.diags = before
	for i, d := range found {
		if i == 0 {
			d.Notes = append(d.Notes, "`"+c.text(at)+"` is another name for `"+c.aliasFor(at)+"`, declared with `=`")
		}
		c.tell(d)
	}
	c.inPlaceOf = at
	c.enterFile(file)
}

// aliasFor writes what a use of an alias stands for, for a message: the right side of
// its declaration, with the type arguments in place.
func (c *checker) aliasFor(node int32) string {
	whole, name := node, c.tree.Node(node)
	if name.Kind == syntax.NodeInstance || name.Kind == syntax.NodeIndex {
		node = c.strip(name.A)
	}
	o := c.info.Objects[c.info.Ref[node]]
	if o.generic != 0 && o.state == resolved {
		params, given := c.gdecls[o.generic-1].params, c.argsAt(whole)
		if len(params) == len(given) {
			return c.typeName(c.info.Types.Subst(o.Type, params, given))
		}
	}
	return c.text(c.tree.Node(o.spec).B)
}

// aliasOfItself reports an alias that is needed to say what it stands for, as in
// `type Rows = []Rows`: use is where it is named.
func (c *checker) aliasOfItself(use int32, obj int32) {
	c.circles++
	o := c.info.Objects[obj]
	spec := c.tree.Node(o.spec)
	d := diag.Diagnostic{
		Code:    diag.RecursiveType,
		Message: "`" + o.Name + "` is declared as another name for a type that is made of `" + o.Name + "`",
		Primary: diag.Label{Span: c.span(use), Text: "what `" + o.Name + "` stands for is not known here"},
		Related: []diag.Label{{Span: c.span(o.Ident), Text: "declared here with `=`"}},
		Notes:   []string{"an alias is replaced by the type it stands for wherever it is written, and here that would never end; a type of its own, declared without `=`, has a name that its parts can refer to"},
	}
	written, list := c.tree.Node(c.strip(spec.B)), ""
	if spec.C != 0 {
		list = c.tree.File.Slice(c.brackets(c.span(spec.A).End, spec.C, spec.Span.End))
	}
	if c.indirect > c.readFrom && written.Kind != syntax.NodeIdent && written.Kind != syntax.NodeInstance && written.Kind != syntax.NodeSelector {
		// Behind a slice, a pointer or a map the name is fine in a type of its own.
		shape := c.tree.File.Slice(c.span(spec.B))
		if at := strings.Index(shape, "{"); at >= 0 && strings.Contains(shape, "\n") {
			shape = shape[:at] + "{ ... }"
		}
		d.Help = []string{"declare a type of its own: `type " + o.Name + list + " " + shape + "`"}
	}
	c.tell(d)
}

// aliasTooDeep reports a use of an alias whose type arguments make a type, t, that is
// deeper than a type argument may be, or made of more types: aliases that each use the
// one before twice would grow without a bound that the program shows.
func (c *checker) aliasTooDeep(node int32, obj int32, t types.Type) {
	o := c.info.Objects[obj]
	c.report(diag.Diagnostic{
		Code:    diag.TypeTooDeep,
		Message: "`" + c.text(node) + "` stands for a type that is " + c.beyond(t),
		Primary: diag.Label{Span: c.span(node), Text: "`" + o.Name + "` is replaced by the type it stands for, with this type argument in place"},
		Related: []diag.Label{{Span: c.span(o.Ident), Text: "`" + o.Name + "` is declared here"}},
		Notes:   []string{"what type arguments make may be at most " + strconv.Itoa(types.MaxDepth) + " types deep, and made of at most " + strconv.Itoa(types.MaxParts) + ", for an alias as for a type of its own"},
		Help:    []string{"declare a type of its own for a part of it, without `=`: a declared type counts as one"},
	})
}

// aliasTooLarge reports an alias that is declared as a type made of more types than one
// may be: each of several aliases that names the one before twice doubles it.
func (c *checker) aliasTooLarge(obj int32, t types.Type) {
	o := c.info.Objects[obj]
	c.report(diag.Diagnostic{
		Code:    diag.TypeTooDeep,
		Message: "`" + o.Name + "` stands for a type that is " + c.beyond(t),
		Primary: diag.Label{Span: c.span(c.tree.Node(o.spec).B), Text: "every alias that is named here is replaced by the type it stands for"},
		Related: []diag.Label{{Span: c.span(o.Ident), Text: "`" + o.Name + "` is declared here"}},
		Notes:   []string{"an alias that names another one twice stands for twice as much as that one, and the next one for twice as much again"},
		Help:    []string{"declare a type of its own for a part of it, without `=`: a declared type counts as one"},
	})
}

// aliasNotFormed reports a use of an alias whose type arguments make of its right side
// what is no type of the language: found is what the reading in place had to say.
func (c *checker) aliasNotFormed(node int32, obj int32, given []types.Type, found []diag.Diagnostic) {
	T := &c.info.Types
	o := c.info.Objects[obj]
	params := c.gdecls[o.generic-1].params
	if o.state == resolved {
		if bad := c.malformed(T.Subst(o.Type, params, given), 0); bad.kind != formedWell {
			c.aliasMakes(node, obj, given, bad)
			return
		}
	}
	if len(found) == 0 {
		// A type that the right side or an argument names could not be declared, which
		// was reported where it is.
		return
	}
	d := found[0]
	related := []diag.Label{{Span: d.Primary.Span, Text: d.Primary.Text}}
	related = append(related, d.Related...)
	d.Related = related
	d.Primary = diag.Label{Span: c.span(node), Text: "these type arguments make no type of what `" + o.Name + "` is declared as"}
	d.Fixes, d.Help = []diag.Fix{}, []string{}
	d.Notes = append(d.Notes, c.aliasArgs(node, obj, given))
	c.report(d)
}

// aliasMakes reports a use of an alias whose type arguments make a type that is none:
// bad is that type, and what is wrong with it.
func (c *checker) aliasMakes(node int32, obj int32, given []types.Type, bad unformed) {
	written := "`" + c.text(node) + "`"
	d := diag.Diagnostic{
		Code:    diag.TypeNotFormed,
		Message: written + " needs the type `" + c.typeName(bad.typ) + "`, which is no type",
		Primary: diag.Label{Span: c.span(node), Text: "these type arguments make the type `" + c.typeName(bad.typ) + "`"},
		Related: []diag.Label{{Span: c.span(c.info.Objects[obj].Ident), Text: "`" + c.info.Objects[obj].Name + "` is declared here"}},
	}
	c.notFormedText(&d, bad, written+" needs")
	d.Notes = append(d.Notes, c.aliasArgs(node, obj, given))
	c.report(d)
}

// aliasArgs says, for a message on a use of an alias, what its type parameters are.
func (c *checker) aliasArgs(node int32, obj int32, given []types.Type) string {
	names := []string{}
	for i, p := range c.gdecls[c.info.Objects[obj].generic-1].params {
		names = append(names, "`"+c.info.Types.String(p)+"` is `"+c.typeName(given[i])+"`")
	}
	return "an alias stands for the type it is declared as, with the type arguments in place: in `" + c.text(node) + "` " + strings.Join(names, ", ")
}

// writtenAliases checks what every use of an alias with type parameters stands for, as
// writtenInstances does for the instances of a type. Such a use may stand in the
// declaration of a type, where it is wrong for every instance of that: it is told first,
// and said gets the type that is none, which is not told again for an instance.
func (c *checker) writtenAliases(said map[types.Type]bool) {
	for _, use := range c.aliasUses {
		bad := c.malformed(use.typ, 0)
		if bad.kind == formedWell {
			continue
		}
		o, given := c.info.Objects[use.obj], c.argsAt(use.node)
		if c.wrongArg(given) || c.saidThere(o.Type, c.gdecls[o.generic-1].params, given, bad, 0) {
			continue
		}
		said[bad.typ] = true
		c.from(use.node)
		c.aliasMakes(use.node, use.obj, given, bad)
	}
}

// argsAt returns the type arguments that a use of an alias writes.
func (c *checker) argsAt(node int32) []types.Type {
	n := c.tree.Node(node)
	if n.Kind == syntax.NodeIndex {
		return []types.Type{c.info.TypeOf[n.B]}
	}
	given := []types.Type{}
	for i := 0; i < c.tree.ListLen(n.B); i++ {
		given = append(given, c.info.TypeOf[c.tree.ListAt(n.B, i)])
	}
	return given
}

// modeWords returns the mode of a receiver as it is written, with a space before it.
func modeWords(flag uint32) string {
	switch {
	case flag&syntax.FlagSink != 0:
		return " sink"
	case flag&syntax.FlagInout != 0 && flag&syntax.FlagVar != 0:
		return " inout var"
	case flag&syntax.FlagInout != 0:
		return " inout"
	}
	return ""
}

// methodOnGenericAlias reports a method whose receiver is an alias with type
// parameters: base is the alias in the receiver, and mode the mode of that, with a space
// before it.
func (c *checker) methodOnGenericAlias(base int32, obj int32, method string, mode string) {
	T := &c.info.Types
	o := c.info.Objects[obj]
	list, taken := c.asDeclared(obj, o.Name)
	d := diag.Diagnostic{
		Code:    diag.BadReceiver,
		Message: "a method cannot be declared on `" + taken + "`, which is another name for `" + c.typeName(o.Type) + "`",
		Primary: diag.Label{Span: c.span(base), Text: "this is an alias, not a type of its own"},
		Related: []diag.Label{{Span: c.span(o.Ident), Text: "declared here with `=`"}},
		Notes:   []string{"a method belongs to a type that the same package declares with `type`, without `=`"},
	}
	other := ""
	if origin := T.Origin(o.Type); origin != types.Invalid && T.Package(origin) == c.at {
		d.Help = append(d.Help, "declare it on the type, as in `func (x"+mode+" "+c.typeName(origin)+") "+method+"()`, if every instance can have it")
		other = "or "
	}
	if method == types.Cleanup {
		// A function of that name would run nowhere by itself.
		c.report(d)
		return
	}
	d.Help = append(d.Help, other+"write a function that takes "+article(taken)+", as in `func "+method+list+"(x "+taken+")`")
	c.report(d)
}
