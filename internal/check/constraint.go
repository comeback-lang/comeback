package check

import (
	"strconv"
	"strings"

	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/syntax"
	"github.com/comeback-lang/comeback/internal/types"
)

// This file checks what generic code declares: a constraint with its type set, the list
// of type parameters of a declaration, and the type arguments such a declaration is
// given.

// genericDecl is a function or a type that is declared with type parameters.
type genericDecl struct {
	node   int32 // the function declaration, or the type spec
	list   int32 // its list of type parameters
	name   string
	isType bool
	alias  bool  // with isType: another name for a type, declared with `=`
	local  bool  // a type declared in a function
	scope  int32 // with local: the block that declares it
	state  uint8 // unresolved, resolving or resolved
	params []types.Type
	idents []int32 // where each parameter is named
	objs   []int32 // the object of each parameter
	// typ is, for a type that a package declares, the named type; an alias has none.
	typ types.Type
	// method is set for a method that is a template: one of a type with type
	// parameters, or one with type parameters of its own. recv is then the
	// declaration of its type when that has type parameters, as its position plus
	// one, and names are the names that the receiver gives them, as in
	// `func (l List[T]) Len() int`. The parameters of the method are those of its
	// type, under these names, followed by its own.
	method bool
	recv   int32
	names  []int32
}

// rawTerm is one term of a list as it is written: a type, or `~T`.
type rawTerm struct {
	node  int32      // the term; for `~T` with its mark
	typ   types.Type // for `~T` the T
	tilde bool
}

// termLine is one line of an interface that is no method: an interface that is
// embedded, or a list of terms.
type termLine struct {
	node   int32
	raw    []rawTerm
	embeds bool  // the line is one interface: raw holds the terms it lists
	all    bool  // with embeds: the interface lists no terms, and admits every type
	flags  uint8 // with embeds: what the interface says as a constraint
	only   bool  // the line makes the interface a constraint only
	listed bool  // the line gives the interface member types
	valid  bool
}

// keyLater is a map type whose key mentions a type parameter of a list that is still
// being read, or holds an instance that is not made yet: whether the key can be compared
// is known when the list is, or when every type is declared. file is where it is written.
type keyLater struct {
	node int32
	key  types.Type
	file int32
}

// resultLater is a result type that mentions a type parameter of a list that is being
// read, or that is written before every type of the program is declared: its error, and
// with whole its value too, are checked when they are known. file is where it is written.
type resultLater struct {
	value, err         types.Type
	valueNode, errNode int32
	whole              bool
	file               int32
}

// argCheck is a use of a declaration with type parameters whose type arguments wait to
// be checked: given holds them as they were read, and valid is unset when one of them
// is no type.
type argCheck struct {
	g     int32
	node  int32
	args  []int32
	given []types.Type
	valid bool
	// lead counts the type arguments at the start of given that no list wrote: those
	// of the type of a method, which stand for the type parameters of the type.
	lead int
}

// valueUse is a declared type that stands where a type of values is expected, met
// before its declaration was resolved.
type valueUse struct {
	node int32
	typ  types.Type
}

// addGeneric notes a declaration with type parameters, under the key that uses find
// it by: empty for one that no use can name.
func (c *checker) addGeneric(key string, d genericDecl) int32 {
	c.gdecls = append(c.gdecls, d)
	g := int32(len(c.gdecls) - 1)
	if key != "" {
		c.gAt[key] = g + 1
	}
	return g
}

// genericOf finds the declaration with type parameters that a node names.
func (c *checker) genericOf(node int32) (int32, bool) {
	node = c.strip(node)
	if c.tree.Node(node).Kind == syntax.NodeSelector {
		c.qualify(node)
		if g := c.gSel[node]; g != 0 {
			return g - 1, true
		}
	}
	n := c.tree.Node(node)
	switch n.Kind {
	case syntax.NodeIdent:
		name := c.tree.Name(node)
		if obj := c.lookup(name); obj != 0 {
			// A type that a package declares with type parameters.
			if o := c.info.Objects[obj]; o.Kind == ObjType && o.generic != 0 {
				return o.generic - 1, true
			}
			return 0, false
		}
		if g, ok := c.localGeneric(name); ok {
			return g, true
		}
		if g := c.gAt[c.leftKey(c.at, name)]; g != 0 {
			return g - 1, true
		}
	}
	return 0, false
}

// localGeneric finds the type with type parameters that a function declares under a
// name, where the block that declares it is still open: the last one declared, which
// is the innermost.
func (c *checker) localGeneric(name string) (int32, bool) {
	for g := len(c.gdecls) - 1; g >= 0; g-- {
		d := c.gdecls[g]
		if !d.local || d.name != name {
			continue
		}
		for s := c.current; s >= 0; s = c.scopes[s].parent {
			if s == d.scope {
				return int32(g), true
			}
		}
	}
	return 0, false
}

// constraintExpr resolves a type where a constraint may stand: the type of a type
// declaration, a line of an interface, a term, and the constraint of a type parameter.
func (c *checker) constraintExpr(node int32) types.Type {
	for n := node; ; n = c.tree.Node(n).A {
		c.asConstraint[n] = true
		if c.tree.Node(n).Kind != syntax.NodeParen {
			break
		}
	}
	return c.typeExpr(node)
}

// forValue checks a type that stands where a value has its type: an interface that is
// a constraint only is none.
func (c *checker) forValue(node int32, t types.Type) types.Type {
	T := &c.info.Types
	if T.Kind(t) == types.KindNamed {
		if spec := T.Decl(t); spec != 0 {
			if obj := c.info.Ref[c.tree.Node(spec).A]; obj != 0 && (c.info.Objects[obj].state != resolved || !c.typesDone && T.Underlying(t) == types.Invalid) {
				// What it is declared as is not known yet.
				c.valueUses = append(c.valueUses, valueUse{node: node, typ: t})
				return t
			}
		}
	}
	if !T.IsConstraintOnly(t) {
		return t
	}
	c.constraintAsType(node, t)
	return types.Invalid
}

// checkValueUses asks again about the declared types that forValue met too early.
func (c *checker) checkValueUses() {
	for i := 0; i < len(c.valueUses); i++ {
		u := c.valueUses[i]
		if c.info.Types.IsConstraintOnly(u.typ) {
			c.from(u.node)
			c.constraintAsType(u.node, u.typ)
		}
	}
	c.valueUses = []valueUse{}
}

// constraintAsType reports an interface that is a constraint only where a type of
// values is expected.
func (c *checker) constraintAsType(node int32, t types.Type) {
	T := &c.info.Types
	name := c.typeName(t)
	d := diag.Diagnostic{
		Code:    diag.ConstraintAsType,
		Message: "`" + name + "` is a constraint, and no value has it as its type",
		Primary: diag.Label{Span: c.span(node), Text: "a type of values is expected here"},
	}
	flags := T.ConstraintFlags(t)
	tilde := ""
	for i := 0; i < T.NumTerms(t) && tilde == ""; i++ {
		if term := T.TermAt(t, i); term.Tilde {
			tilde = "~" + c.typeName(term.Type)
		}
	}
	switch {
	case T.Kind(t) != types.KindNamed && T.NumTerms(t) == 0 && T.NumIMethods(t) == 0:
		// One of the predeclared constraints, by its own name.
		d.Notes = []string{"`" + name + "` is the set of the types " + flagMeans(flags) + ": it says which types a type parameter may stand for, and is no type itself"}
	case tilde != "":
		d.Notes = []string{"`" + name + "` has the term `" + tilde + "`, which stands for every type declared as " + article(tilde[1:]) + ": such an interface is a set of types for a type parameter to stand for"}
	case flags&^types.ConsOnly != 0:
		d.Notes = []string{"`" + name + "` embeds `" + flagName(flags) + "`, the set of the types " + flagMeans(flags) + ": such an interface is a set of types for a type parameter to stand for"}
	default:
		d.Notes = []string{"an interface that has a `~T` term, or that embeds `comparable`, `copyable`, `cloneable`, `returnable`, `unshared` or another such interface, is a set of types for a type parameter to stand for"}
	}
	d.Help = []string{"declare a type parameter with this constraint, as in `func f[T " + name + "](x T)`, and give the value the type `T`"}
	if tilde != "" && T.NumIMethods(t) == 0 && flags&^types.ConsOnly == 0 {
		d.Help = append(d.Help, "a value that holds one of several types has a closed union as its type: an interface that lists them by name, without `~`")
	}
	if T.Kind(t) == types.KindNamed {
		if spec := T.Decl(t); spec != 0 {
			d.Related = []diag.Label{{Span: c.span(c.tree.Node(spec).A), Text: "`" + name + "` is declared here"}}
		}
	}
	c.report(d)
}

// resultTermNotes say why a result type is no term of a constraint, and which
// constraint admits one.
var resultTermNotes = []string{
	"a type argument is the type of a value that is there; a result is handled first, with `or` or with `if v := ...`",
	"the one constraint that admits result types is `returnable`, which stands alone: a function with such a type parameter moves the value on, and never looks at it",
}

// howGiven ends the help that offers a predeclared constraint for the type parameter p:
// it says where the constraint goes. `returnable` stands alone, so there the new
// constraint takes its place.
func (c *checker) howGiven(p types.Type) string {
	if in := c.inPlace(p); in != "" {
		return in
	}
	return ", alone or embedded in the interface that constrains it"
}

// inPlace ends a help that offers the type parameter p another constraint, where its
// own is `returnable`: that one stands alone, so the new one takes its place. For
// every other parameter it is empty.
func (c *checker) inPlace(p types.Type) string {
	T := &c.info.Types
	if q := T.MayBeResult(p); q != types.Invalid && q == T.Underlying(p) {
		return " in place of `" + c.constraintName(T.ParamConstraint(q)) + "`: `" + c.typeName(q) + "` then stands for no result type"
	}
	return ""
}

// asReturnable names the constraint of the type parameter p, which is `returnable`, as
// its declaration writes it: by another name where it is a declared interface that
// embeds `returnable`.
func (c *checker) asReturnable(p types.Type) string {
	written := c.constraintName(c.info.Types.ParamConstraint(p))
	if written == "returnable" {
		return "`returnable`"
	}
	return "`" + written + "`, which is `returnable`"
}

// flagName names the first predeclared constraint among flags.
func flagName(flags uint8) string {
	switch {
	case flags&types.ConsComparable != 0:
		return "comparable"
	case flags&types.ConsCopyable != 0:
		return "copyable"
	case flags&types.ConsReturnable != 0:
		return "returnable"
	case flags&types.ConsUnshared != 0 && flags&types.ConsCloneable == 0:
		return "unshared"
	}
	return "cloneable"
}

// flagMeans says what the types of the first predeclared constraint among flags have
// in common: it follows "the types".
func flagMeans(flags uint8) string {
	switch {
	case flags&types.ConsComparable != 0:
		return "that can be compared with `==`"
	case flags&types.ConsCopyable != 0:
		return "whose values are copied, the copy types"
	case flags&types.ConsReturnable != 0:
		return "a function may return, the result types among them"
	case flags&types.ConsUnshared != 0 && flags&types.ConsCloneable == 0:
		return "there are, those with the marker `unsafe.NoShare` among them, whose values one goroutine at a time may reach"
	}
	return "that `clone` accepts and that hold no raw pointer"
}

// flagHas says what a type of the first predeclared constraint among flags has: it
// follows "no type".
func flagHas(flags uint8) string {
	switch {
	case flags&types.ConsComparable != 0:
		return "that can be compared with `==`"
	case flags&types.ConsCopyable != 0:
		return "that is a copy type"
	}
	return "that `clone` accepts and that holds no raw pointer"
}

// constraintName writes a constraint for a message. The short form is written as it
// is in a list of type parameters: its terms, without `interface{ }` around them.
func (c *checker) constraintName(t types.Type) string {
	T := &c.info.Types
	if t == types.Invalid || T.Kind(t) != types.KindInterface || T.NumTerms(t) == 0 || T.NumIMethods(t) > 0 || T.ConstraintFlags(t)&^types.ConsOnly != 0 {
		return c.typeName(t)
	}
	names := []string{}
	for i := 0; i < T.NumTerms(t); i++ {
		term := T.TermAt(t, i)
		names = append(names, pick(term.Tilde, "~", "")+c.typeName(term.Type))
	}
	return strings.Join(names, " | ")
}

// tildeTerm resolves a `~T` term to its T, which must be its own underlying type. list
// is the list the term stands in, or zero for a term that stands alone.
func (c *checker) tildeTerm(term int32, list int32) types.Type {
	T := &c.info.Types
	inner := c.tree.Node(term).A
	t := c.constraintExpr(inner)
	if t == types.Invalid {
		return types.Invalid
	}
	text := c.text(inner)
	at := c.span(term)
	mark := source.Span{Start: at.Start, End: c.span(inner).Start}
	d := diag.Diagnostic{
		Code:    diag.BadConstraint,
		Primary: diag.Label{Span: at},
		Notes:   []string{"`~U` admits every type whose underlying type is `U`, so `U` is a type that is its own underlying type, such as `int`, `[]string` or `map[string]int`"},
	}
	c.resolveNamed(t)
	interfaceType, _ := c.isInterface(t)
	switch {
	case T.IsParam(t):
		d.Message = "`~" + text + "` names a type parameter"
		d.Primary.Text = "`" + text + "` stands for a type that is not known here"
		if decl := T.Decl(t); decl != 0 {
			d.Related = []diag.Label{{Span: c.span(decl), Text: "`" + text + "` is a type parameter"}}
		}
	case interfaceType:
		d.Message = "`~" + text + "` names an interface"
		d.Primary.Text = "`~` stands before a type such as `int` or `[]string`, and `" + text + "` is an interface"
		d.Notes = []string{"`~U` admits every type whose underlying type is `U`; an interface is named without `~`, and gives what it asks for to the interface that names it"}
		if list == 0 || c.tree.ListLen(list) == 1 || (T.NumIMethods(t) == 0 && T.ConstraintFlags(t)&^types.ConsOnly == 0) {
			d.Fixes = []diag.Fix{{Span: mark, Replacement: "", Text: "remove the `~`"}}
		} else {
			// Without its mark it would be an interface that asks for more than a
			// list of types, which is no term of a list.
			d.Help = []string{"`" + text + "` asks for more than a list of types: name it on a line of its own in an interface, without `~`, where it narrows what the other lines admit"}
		}
	case T.Kind(t) == types.KindNamed:
		d.Message = "`~" + text + "` names a declared type"
		under := T.Underlying(t)
		switch {
		case under == types.Invalid:
			d.Primary.Text = "`" + text + "` is declared as another type, and `~` stands before that one"
		case T.Kind(under) == types.KindEnum:
			d.Primary.Text = "`" + text + "` is a closed enum, and no other type has its members"
			d.Notes = []string{"`~U` admits every type whose underlying type is `U`; a closed enum is admitted by its name alone"}
			d.Fixes = []diag.Fix{{Span: mark, Replacement: "", Text: "remove the `~`, to admit `" + text + "` itself"}}
		default:
			d.Primary.Text = "the underlying type of `" + text + "` is `" + c.typeName(under) + "`"
			wide, listed := "~"+c.typeName(under), false
			for k := 0; list != 0 && k < c.tree.ListLen(list); k++ {
				if other := c.tree.ListAt(list, k); other != term && strings.ReplaceAll(c.text(other), " ", "") == wide {
					listed = true
				}
			}
			if listed {
				// The term that is meant stands in the list already.
				d.Fixes = []diag.Fix{{Span: c.termSpan(term), Replacement: "", Text: "remove `~" + text + "`: `" + wide + "` admits `" + text + "` already"}}
			} else {
				d.Fixes = []diag.Fix{
					{Span: at, Replacement: wide, Text: "to admit every type declared as " + c.a(under) + ", `" + text + "` among them"},
					{Span: mark, Replacement: "", Text: "to admit `" + text + "` alone, remove the `~`"},
				}
			}
		}
	default:
		c.info.TypeOf[term] = t
		return t
	}
	c.report(d)
	return types.Invalid
}

// rawTerms resolves a list of terms `A | ~B | C`, each as it is written.
func (c *checker) rawTerms(list int32) ([]rawTerm, bool) {
	raw, valid := []rawTerm{}, true
	for k := 0; k < c.tree.ListLen(list); k++ {
		term := c.tree.ListAt(list, k)
		if c.tree.Node(term).Kind == syntax.NodeTilde {
			t := c.tildeTerm(term, list)
			if t == types.Invalid {
				valid = false
				continue
			}
			raw = append(raw, rawTerm{node: term, typ: t, tilde: true})
			continue
		}
		t := c.constraintExpr(term)
		if t == types.Invalid {
			valid = false
			continue
		}
		raw = append(raw, rawTerm{node: term, typ: t})
	}
	return raw, valid
}

// termLine resolves one line of an interface that is no method. The methods of an
// interface it embeds are added to methods.
func (c *checker) termLine(e int32, methods *[]types.IMethod, from *[]int32) termLine {
	T := &c.info.Types
	en := c.tree.Node(e)
	line := termLine{node: e, raw: []rawTerm{}, valid: true}
	if c.tree.ListLen(en.A) == 1 && c.tree.Node(c.tree.ListAt(en.A, 0)).Kind != syntax.NodeTilde {
		// One type alone on a line is an embedded interface, or a union of one member.
		term := c.tree.ListAt(en.A, 0)
		if c.embedsItself(term) {
			line.valid = false
			return line
		}
		t := c.constraintExpr(term)
		if t == types.Invalid {
			line.valid = false
			return line
		}
		is, known := c.isInterface(t)
		if is && !known {
			// Still being declared, and reached through a slice or a map.
			c.embedsItself(term)
			line.valid = false
			return line
		}
		if !is {
			line.raw = append(line.raw, rawTerm{node: term, typ: t})
			line.listed = true
			return line
		}
		c.embedded[term] = true
		t = c.interfaceAs(t)
		for k := 0; k < T.NumIMethods(t); k++ {
			if !c.method(methods, from, T.IMethod(t, k), term, false) {
				line.valid = false
			}
		}
		line.embeds = true
		line.flags = T.ConstraintFlags(t) &^ types.ConsOnly
		line.only = T.IsConstraintOnly(t)
		if T.NumTerms(t) == 0 {
			line.all = true
			return line
		}
		// An interface that lists types gives them to the one that embeds it.
		for k := 0; k < T.NumTerms(t); k++ {
			term2 := T.TermAt(t, k)
			line.raw = append(line.raw, rawTerm{node: term, typ: term2.Type, tilde: term2.Tilde})
		}
		line.listed = true
		return line
	}
	line.listed = true
	line.raw, line.valid = c.rawTerms(en.A)
	for _, r := range line.raw {
		if r.tilde {
			line.only = true
			continue
		}
		if c.indirect > 0 && c.shapeLater(r.typ) {
			// Behind a slice, a pointer or a map a type may hold what is being
			// declared, and is not asked for: see checkUnions.
			continue
		}
		if is, _ := c.isInterface(r.typ); is {
			line.only = line.only || T.IsConstraintOnly(c.interfaceAs(r.typ))
		}
	}
	return line
}

// termSpan returns what a fix removes to take one term out of a list: the term and
// the `|` that joins it to the others.
func (c *checker) termSpan(term int32) source.Span {
	span := c.memberSpan(term)
	if span != c.span(term) {
		return span
	}
	// The first of the list: the `|` after it goes with it, and so does a comment that
	// stands between the two, which speaks of the term.
	text := c.tree.File.Text
	end := span.End
	for end < len(text) {
		if text[end] == ' ' || text[end] == '\t' {
			end++
			continue
		}
		if close := strings.Index(text[end:], "*/"); strings.HasPrefix(text[end:], "/*") && close > 0 && !strings.Contains(text[end:end+close], "\n") {
			end += close + 2
			continue
		}
		break
	}
	if end < len(text) && text[end] == '|' {
		end++
		for end < len(text) && (text[end] == ' ' || text[end] == '\t') {
			end++
		}
		if end < len(text) && text[end] == '\n' {
			// The list goes on on the next line: the term that follows takes the
			// place of this one.
			end++
			for end < len(text) && (text[end] == ' ' || text[end] == '\t') {
				end++
			}
		}
		return source.Span{Start: span.Start, End: end}
	}
	return span
}

// resultTerm is the message for a term that is a result type, or a type that may stand
// for one: no list of types holds a result.
func (c *checker) resultTerm(r rawTerm) diag.Diagnostic {
	T := &c.info.Types
	name := c.typeName(r.typ)
	if r.tilde {
		name = c.text(r.node)
	}
	d := diag.Diagnostic{
		Code:    diag.BadConstraint,
		Message: "`" + name + "` is listed as a term, and no list of types holds a result",
		Primary: diag.Label{Span: c.span(r.node), Text: "a result may hold an error that nothing has handled"},
		Notes:   resultTermNotes,
	}
	if p := T.MayBeResult(r.typ); p != types.Invalid {
		d.Primary.Text = "`" + c.typeName(p) + "` may stand for a result type, which may hold an error that nothing has handled"
	}
	return d
}

// flatten turns the terms of one line, as they are written, into the terms of a type
// set: an interface that lists types stands for them, and `any` for every type. It
// reports the terms a type set cannot have. every is set when the line admits every
// type.
func (c *checker) flatten(l termLine) ([]types.Term, bool, bool) {
	T := &c.info.Types
	terms, every, valid := []types.Term{}, l.embeds && l.all, l.valid
	admits := func(term types.Term, t types.Type) bool {
		T.Ask()
		does := T.Covers(term, t)
		c.answered()
		return does
	}
	if l.embeds {
		for _, r := range l.raw {
			terms = append(terms, types.Term{Type: r.typ, Tilde: r.tilde})
		}
		return terms, every, valid
	}
	plain := []bool{}
	for _, r := range l.raw {
		plain = append(plain, false)
		if c.inList > 0 && !T.MayCarryError(r.typ) && T.Mentions(r.typ) && (r.tilde || !T.IsParam(r.typ)) {
			// The constraints of the list that is being read are not all known yet.
			c.termsLater = append(c.termsLater, r)
		}
		if r.tilde {
			plain[len(plain)-1] = true
			if T.MayCarryError(r.typ) {
				c.report(c.resultTerm(r))
				valid = false
				continue
			}
			terms = append(terms, types.Term{Type: r.typ, Tilde: true})
			continue
		}
		text := c.text(r.node)
		d := diag.Diagnostic{Code: diag.BadConstraint, Primary: diag.Label{Span: c.span(r.node)}}
		c.resolveNamed(r.typ)
		is, known := c.isInterface(r.typ)
		if is && known {
			r.typ = c.interfaceAs(r.typ)
		}
		switch {
		case T.IsParam(r.typ):
			d.Message = "the type parameter `" + text + "` is listed as a term"
			d.Primary.Text = "`" + text + "` stands for a type that is not known here"
			d.Notes = []string{"the terms of a constraint are types that are known where it is written; what a type parameter stands for is said by its own constraint"}
			if decl := T.Decl(r.typ); decl != 0 {
				d.Related = []diag.Label{{Span: c.span(decl), Text: "`" + text + "` is a type parameter"}}
			}
		case T.MayCarryError(r.typ):
			d = c.resultTerm(r)
		case is && !known:
			if !c.embedsItself(r.node) {
				d.Message = "`" + text + "` is listed in its own declaration"
				d.Primary.Text = "the types `" + text + "` lists are needed here, and they are still being listed"
				c.report(d)
			}
			valid = false
			continue
		case is && T.ConstraintFlags(r.typ)&^types.ConsOnly != 0:
			name := flagName(T.ConstraintFlags(r.typ))
			d.Message = "`" + text + "` is listed as a term beside others"
			d.Primary.Text = "`" + name + "` is the set of the types " + flagMeans(T.ConstraintFlags(r.typ)) + ", which no list of types can be joined with"
			if text != name {
				d.Primary.Text = "`" + text + "` embeds `" + name + "`, which no list of types can be joined with"
			}
			d.Notes = []string{"`comparable`, `copyable` and `cloneable` stand alone as a constraint, or on a line of their own in an interface, where they narrow the types the other lines admit"}
			if T.ConstraintFlags(r.typ)&types.ConsReturnable != 0 {
				d.Notes = []string{"`returnable` stands alone as a constraint: it admits every type already, and every result type with them"}
			}
		case is && T.NumIMethods(r.typ) > 0:
			d.Message = "`" + text + "` asks for methods, and is listed as a term beside others"
			d.Primary.Text = "an interface with methods is no term of a list"
			d.Notes = []string{"the terms of a list are types, and interfaces that only list types; an interface with methods stands on a line of its own in an interface, where every type the other lines admit must have its methods"}
		case is && T.NumTerms(r.typ) == 0:
			// `any`: every type.
			every = true
			continue
		case is:
			for i := 0; i < T.NumTerms(r.typ); i++ {
				terms = append(terms, T.TermAt(r.typ, i))
			}
			continue
		default:
			plain[len(plain)-1] = true
			terms = append(terms, types.Term{Type: r.typ})
			continue
		}
		c.report(d)
		valid = false
	}
	// Two terms that are written and admit one type: the second says nothing.
	for k := 0; k < len(l.raw) && valid; k++ {
		for i := 0; i < k; i++ {
			a, b := l.raw[i], l.raw[k]
			if !plain[i] || !plain[k] {
				continue
			}
			ta, tb := types.Term{Type: a.typ, Tilde: a.tilde}, types.Term{Type: b.typ, Tilde: b.tilde}
			switch {
			case ta == tb:
				c.report(diag.Diagnostic{
					Code:    diag.BadConstraint,
					Message: "`" + c.text(b.node) + "` is listed twice",
					Primary: diag.Label{Span: c.span(b.node), Text: "listed again here"},
					Related: []diag.Label{{Span: c.span(a.node), Text: "first listed here"}},
					Notes:   []string{"each term of a constraint is listed once"},
					Fixes:   []diag.Fix{{Span: c.termSpan(b.node), Replacement: "", Text: "remove the second one"}},
				})
			case ta.Tilde && !tb.Tilde && admits(ta, tb.Type):
				c.overlap(a, b)
			case tb.Tilde && !ta.Tilde && admits(tb, ta.Type):
				c.overlap(b, a)
			default:
				continue
			}
			valid = false
			break
		}
	}
	return terms, every, valid
}

// overlap reports a type that is listed beside a `~U` term which admits it already.
func (c *checker) overlap(wide rawTerm, narrow rawTerm) {
	c.report(diag.Diagnostic{
		Code:    diag.BadConstraint,
		Message: "`" + c.text(narrow.node) + "` is listed beside `" + c.text(wide.node) + "`, which admits it already",
		Primary: diag.Label{Span: c.span(narrow.node), Text: "the underlying type of `" + c.text(narrow.node) + "` is `" + c.typeName(wide.typ) + "`"},
		Related: []diag.Label{{Span: c.span(wide.node), Text: "`" + c.text(wide.node) + "` admits every type declared as " + c.a(wide.typ)}},
		Notes:   []string{"each type of a constraint is admitted by one term"},
		Fixes:   []diag.Fix{{Span: c.termSpan(narrow.node), Replacement: "", Text: "remove `" + c.text(narrow.node) + "`"}},
	})
}

// listTerms writes terms for a message: "`~int`, `string`".
func (c *checker) listTerms(terms []types.Term) string {
	names := []string{}
	for i, term := range terms {
		if i == 6 && len(terms) > 7 {
			names = append(names, "and "+strconv.Itoa(len(terms)-6)+" more")
			break
		}
		mark := ""
		if term.Tilde {
			mark = "~"
		}
		names = append(names, "`"+mark+c.typeName(term.Type)+"`")
	}
	return strings.Join(names, ", ")
}

// typeSet builds an interface that is a constraint only from its methods and its
// lines. The types it admits are those every line admits, as in Go.
func (c *checker) typeSet(node int32, methods []types.IMethod, lines []termLine, valid bool) types.Type {
	T := &c.info.Types
	flags := uint8(0)
	all, acc, first := true, []types.Term{}, int32(0)
	for _, l := range lines {
		flags |= l.flags
		terms, every, ok := c.flatten(l)
		if !ok {
			valid = false
			continue
		}
		if every || !valid {
			continue
		}
		if all {
			all, acc, first = false, c.keptTerms(terms), l.node
			continue
		}
		T.Ask()
		both := T.Intersect(acc, terms)
		c.answered()
		if len(both) == 0 {
			c.report(diag.Diagnostic{
				Code:    diag.BadConstraint,
				Message: "no type satisfies this constraint",
				Primary: diag.Label{Span: c.span(l.node), Text: c.listTerms(T.Normalize(terms)) + pick(len(T.Normalize(terms)) == 1, " admits", " admit") + " no type that the lines before admit"},
				Related: []diag.Label{{Span: c.span(first), Text: "the lines up to here admit " + c.listTerms(acc)}},
				Notes:   []string{"an interface that lists types on several lines admits the types that every one of the lines admits"},
				Help:    []string{"to admit the types of both lines, join them in one list with `|`"},
			})
			valid = false
			continue
		}
		acc = both
	}
	if !valid {
		return types.Invalid
	}
	if flags&types.ConsReturnable != 0 {
		// `any`, and `returnable` once more, say nothing that it does not say.
		more := len(methods) > 0
		for _, l := range lines {
			more = more || saysMore(l)
		}
		if more {
			c.returnableJoined(methods, lines)
			return types.Invalid
		}
	}
	if !all && flags != 0 {
		// A type that cannot have what `comparable`, `copyable` or `cloneable` ask is
		// not in the set. The terms stay as they are written: the table leaves out the
		// ones that admit no type, and what a term that mentions a type parameter
		// admits is known for its type arguments alone.
		open := false
		for _, term := range acc {
			c.complete(term.Type)
			T.Ask()
			open = !T.Barred(flags, term) || open
			c.answered()
		}
		if !open {
			c.report(diag.Diagnostic{
				Code:    diag.BadConstraint,
				Message: "no type satisfies this constraint",
				Primary: diag.Label{Span: c.span(first), Text: c.listTerms(acc) + pick(len(acc) == 1, " admits", " admit") + " no type " + flagHas(flags)},
				Notes:   []string{"the interface embeds `" + flagName(flags) + "`, which narrows the types its list admits to the types " + flagMeans(flags)},
			})
			return types.Invalid
		}
	}
	return T.Constraint(methods, acc, flags|types.ConsOnly)
}

// returnableJoined reports an interface that embeds `returnable` and says something
// else as well. A type parameter with that constraint may stand for a result type, and
// a result has no methods, is in no list of types, and is not compared or cloned as a
// whole: whatever the interface joined with it, the body could not use, or a result
// type would not have.
func (c *checker) returnableJoined(methods []types.IMethod, lines []termLine) {
	d := diag.Diagnostic{
		Code:    diag.BadConstraint,
		Message: "`returnable` is joined with something else in this constraint",
		Notes:   []string{"`returnable` admits every type, and every result type with them, such as `int ! error`: a result has no methods and is in no list of types, and a value that may hold an error is not compared, copied or cloned in generic code"},
		Help:    []string{"for a function that only moves a value on, write `returnable` alone", "to ask for methods or to list types, leave `returnable` out: the type parameter then stands for no result type"},
	}
	for _, l := range lines {
		if l.flags&types.ConsReturnable != 0 && d.Primary.Span == (source.Span{}) {
			d.Primary = diag.Label{Span: c.span(l.node), Text: "`returnable` stands alone as a constraint"}
			if name := c.text(l.node); name != "returnable" {
				d.Primary.Text = "`" + name + "` embeds `returnable`, which stands alone as a constraint"
			}
			continue
		}
		if len(d.Related) == 0 && saysMore(l) {
			d.Related = []diag.Label{{Span: c.span(l.node), Text: "this line says more about the types"}}
		}
	}
	if len(d.Related) == 0 && len(methods) > 0 {
		m := methods[0]
		if decl := c.info.Funcs[m.Func].Decl; decl != 0 && c.info.Funcs[m.Func].File == c.file {
			d.Related = []diag.Label{{Span: c.span(c.tree.Node(decl).A), Text: "the method `" + m.Name + "` is asked for here"}}
		}
	}
	if len(d.Related) == 0 && len(methods) > 0 {
		// The methods come from an interface that is embedded, declared elsewhere.
		for _, l := range lines {
			if l.embeds && l.flags&types.ConsReturnable == 0 {
				d.Related = []diag.Label{{Span: c.span(l.node), Text: "`" + c.text(l.node) + "` asks for the method `" + methods[0].Name + "`, which says more about the types"}}
				break
			}
		}
	}
	c.report(d)
}

// saysMore reports whether a line of an interface says something that `returnable` does
// not: it lists types, or it embeds an interface that lists some or that is another
// predeclared constraint. The methods an embedded interface asks for are counted with
// the methods of the interface.
func saysMore(l termLine) bool {
	return !l.embeds || !l.all || l.flags&^types.ConsReturnable != 0
}

// constraint resolves what follows the names of a type parameter: an interface, or the
// short form, a list of terms that stands for the interface which lists them.
func (c *checker) constraint(node int32) types.Type {
	T := &c.info.Types
	n := c.tree.Node(node)
	line := termLine{node: node, raw: []rawTerm{}, listed: true, valid: true}
	switch {
	case n.Kind == syntax.NodeTilde:
		if t := c.tildeTerm(node, 0); t != types.Invalid {
			line.raw = append(line.raw, rawTerm{node: node, typ: t, tilde: true})
		} else {
			line.valid = false
		}
	case n.Kind == syntax.NodeUnion:
		line.raw, line.valid = c.rawTerms(n.A)
	default:
		if lit := c.strip(node); c.tree.Node(lit).Kind == syntax.NodeInterfaceType {
			c.inListLit[lit] = true
		}
		t := c.constraintExpr(node)
		if t == types.Invalid {
			return types.Invalid
		}
		if T.IsParam(t) {
			d := diag.Diagnostic{
				Code:    diag.BadConstraint,
				Message: "`" + c.text(node) + "` is a type parameter, not a constraint",
				Primary: diag.Label{Span: c.span(node), Text: "a constraint is expected here"},
				Notes:   []string{"a constraint is an interface, or a list of types such as `~int | ~string`; a type parameter stands for one type, which is not known here"},
				Help:    []string{"where two type parameters would always be the same type, one of them is enough"},
			}
			if decl := T.Decl(t); decl != 0 {
				d.Related = []diag.Label{{Span: c.span(decl), Text: "`" + c.text(node) + "` is declared here"}}
			}
			c.report(d)
			return types.Invalid
		}
		c.resolveNamed(t)
		if is, _ := c.isInterface(t); is {
			// An interface is the constraint itself; a closed union means its members.
			return t
		}
		line.raw = append(line.raw, rawTerm{node: node, typ: t})
	}
	if line.valid && len(line.raw) == 1 && !line.raw[0].tilde {
		// One interface in a list of one, as in `[T (Shape)]`.
		if is, known := c.isInterface(line.raw[0].typ); is && known {
			return line.raw[0].typ
		}
	}
	terms, every, ok := c.flatten(line)
	if !ok {
		return types.Invalid
	}
	if every {
		return c.info.Any
	}
	flags := uint8(0)
	for _, term := range terms {
		if term.Tilde {
			flags = types.ConsOnly
		}
	}
	return T.Constraint([]types.IMethod{}, c.keptTerms(terms), flags)
}

// keptTerms returns the terms of a list without those that say nothing new.
func (c *checker) keptTerms(terms []types.Term) []types.Term {
	T := &c.info.Types
	T.Ask()
	terms = T.Normalize(terms)
	c.answered()
	return terms
}

// typeParams resolves the list of type parameters of a declaration. Every parameter
// becomes a type of its own, and each constraint is read with all the parameters of
// the list in scope, as in `[S ~[]E, E any]`.
//
// A list that is a draft is read a second time (see again.go), with the parameters that
// the first reading made.
func (c *checker) typeParams(g int32) {
	T := &c.info.Types
	d := c.gdecls[g]
	if d.state != unresolved {
		return
	}
	c.gdecls[g].state = resolving
	T.Hold()
	s := saved{}
	if !d.local {
		s = c.enterPackage(d.node)
	}
	c.open()
	outer := c.keysLater
	c.keysLater = []keyLater{}
	outerResults, outerTerms := c.resultsLater, c.termsLater
	c.resultsLater, c.termsLater = []resultLater{}, []rawTerm{}
	c.inList++
	params, idents, objs := []types.Type{}, []int32{}, []int32{}
	again := len(d.params) > 0
	if again {
		params, idents, objs = d.params, d.idents, d.objs
		c.nameParams(objs)
	}
	if !again && d.method && d.recv != 0 {
		// The type parameters of the type of a method, under the names that the
		// receiver gives them. A name that the receiver has too many is no type.
		c.typeParams(d.recv - 1)
		owner := c.gdecls[d.recv-1].params
		for i, ident := range d.names {
			p := types.Invalid
			if i < len(owner) {
				p = owner[i]
			}
			obj := c.add(Object{Kind: ObjType, Name: c.tree.Name(ident), Ident: ident, Type: p, Used: true, state: resolved, Func: -1})
			if c.tree.Node(ident).Kind == syntax.NodeIdent && c.tree.Name(ident) != "_" {
				c.declare(obj)
			}
			if i < len(owner) {
				c.info.TypeOf[ident] = p
				params = append(params, p)
				idents = append(idents, ident)
				objs = append(objs, obj)
			}
		}
		for i := len(d.names); i < len(owner); i++ {
			// A receiver that names too few: the rest have no name in the method.
			params = append(params, owner[i])
			idents = append(idents, d.node)
			objs = append(objs, c.add(Object{Kind: ObjType, Name: "_", Ident: d.node, Type: owner[i], Used: true, state: resolved, Func: -1}))
		}
	}
	entries := 0
	if d.list != 0 {
		entries = c.tree.ListLen(d.list)
	}
	for i := 0; i < entries && !again; i++ {
		e := c.tree.Node(c.tree.ListAt(d.list, i))
		if e.Kind != syntax.NodeTypeParam {
			continue
		}
		for k := 0; k < c.tree.ListLen(e.A); k++ {
			ident := c.tree.ListAt(e.A, k)
			p := T.NewParam(c.tree.Name(ident), ident)
			obj := c.add(Object{Kind: ObjType, Name: c.tree.Name(ident), Ident: ident, Type: p, Used: true, state: resolved, Func: -1})
			c.declare(obj)
			c.info.TypeOf[ident] = p
			params = append(params, p)
			idents = append(idents, ident)
			objs = append(objs, obj)
		}
	}
	c.gdecls[g].params, c.gdecls[g].idents, c.gdecls[g].objs = params, idents, objs
	if !again && d.isType && d.typ != types.Invalid {
		// Before the constraints are read: one of them may name the type.
		T.SetTypeParams(d.typ, params)
	}
	at := 0
	if d.method && d.recv != 0 {
		at = len(c.gdecls[d.recv-1].params)
	}
	// A constraint is no part of what the declaration holds: it may name a type
	// that is being declared, and the list of a type is read from wherever the
	// type is first given type arguments, which may be inside that declaration.
	inPlace, outerDoubt, outerFrom, draft := c.indirect, c.doubt, c.listFrom, false
	c.listFrom = c.depth
	c.indirect = 1
	for i := 0; i < entries; i++ {
		e := c.tree.Node(c.tree.ListAt(d.list, i))
		if e.Kind != syntax.NodeTypeParam {
			continue
		}
		constraint := types.Invalid
		c.doubt = false
		if e.B != 0 {
			constraint = c.constraint(e.B)
		}
		for k := 0; k < c.tree.ListLen(e.A); k++ {
			if c.doubt {
				T.DraftConstraint(params[at], constraint)
			} else {
				T.SetConstraint(params[at], constraint)
			}
			at++
		}
		draft = draft || c.doubt
	}
	c.indirect, c.doubt, c.listFrom = inPlace, outerDoubt, outerFrom
	if draft {
		c.draftLists = append(c.draftLists, g)
	}
	c.inList--
	later := c.keysLater
	c.keysLater = outer
	if draft && c.typesDone {
		// The second reading asks again.
		later, c.resultsLater, c.termsLater = []keyLater{}, []resultLater{}, []rawTerm{}
	}
	for _, k := range later {
		c.mapKey(k.node, k.key)
	}
	// And the result types and the terms, now that it is known which parameters may
	// stand for a result type, in whatever order the list declares them.
	results, terms := c.resultsLater, c.termsLater
	c.resultsLater, c.termsLater = outerResults, outerTerms
	for _, r := range results {
		if r.whole {
			c.distinct(r.value, r.err, r.valueNode, r.errNode)
		} else {
			c.errorHandled(r.err, r.errNode)
		}
	}
	for _, r := range terms {
		if T.MayCarryError(r.typ) {
			c.report(c.resultTerm(r))
		}
	}
	c.close()
	if !d.local {
		c.leave(s)
	}
	c.gdecls[g].state = resolved
	if c.typesDone && c.inList == 0 && c.unsettled == 0 && !c.rereading {
		c.readAgain()
	}
	T.Release()
}

// nameParams declares the type parameters of a list in the scope that was opened for them.
// A name that the list declares twice was reported when the list was first read.
func (c *checker) nameParams(objs []int32) {
	for _, obj := range objs {
		name := c.info.Objects[obj].Name
		if _, twice := c.scopes[c.current].names[name]; !twice && name != "_" {
			c.scopes[c.current].names[name] = obj
		}
	}
}

// openTypeParams opens a scope with the type parameters of a template in it, for its
// signature or its body, and reports whether it did: a function without type
// parameters gets none.
func (c *checker) openTypeParams(fi int32) bool {
	g := c.info.Funcs[fi].generic
	if g == 0 {
		return false
	}
	c.typeParams(g - 1)
	c.openParams(g - 1)
	c.info.Funcs[fi].TParams = c.gdecls[g-1].params
	if d := c.gdecls[g-1]; d.method && d.recv != 0 {
		// The names that the receiver gives the type parameters of its type are
		// the names that a message on the method uses. `_` names nothing, and
		// the type parameter keeps the name of its declaration.
		params, names := []types.Type{}, []string{}
		for i, ident := range d.names {
			if name := c.tree.Name(ident); i < len(d.params) && c.tree.Node(ident).Kind == syntax.NodeIdent && name != "_" {
				params = append(params, d.params[i])
				names = append(names, name)
			}
		}
		c.info.Types.ShowAs(params, names)
	}
	return true
}

// closeTypeParams closes what openTypeParams opened.
func (c *checker) closeTypeParams() {
	c.close()
	c.info.Types.ShowAsDeclared()
}

// openParams opens a scope with the type parameters of a declaration in it, whose
// list was resolved.
func (c *checker) openParams(g int32) {
	g++
	c.open()
	T, params, named := &c.info.Types, c.gdecls[g-1].params, []int32{}
	for i, obj := range c.gdecls[g-1].objs {
		o := c.info.Objects[obj]
		if p := params[i]; !c.gdecls[g-1].isType && T.Final(p) && T.ParamConstraint(p) == types.Invalid {
			// What is wrong with the constraint was said where it is written. The
			// name is then no type to check the function against, so that nothing
			// more is said of what the function does with it. The shape of a type does
			// not depend on the constraints of its list.
			o.Type = types.Invalid
			obj = c.add(o)
		}
		named = append(named, obj)
	}
	c.nameParams(named)
}

// allTypeParams resolves the list of every declaration with type parameters that no
// use has asked for yet, so that what is wrong in one is reported.
func (c *checker) allTypeParams() {
	for g := 0; g < len(c.gdecls); g++ {
		if !c.gdecls[g].local {
			c.typeParams(int32(g))
		}
	}
}

// mapKey checks that the key type of a map can be compared, and reports one that
// cannot. That is asked again once every type is declared: it may rest on what is not final
// yet, such as an instance that is not made, or on a type that is refused later, and whether
// a key can be compared does not depend on the order of the declarations.
func (c *checker) mapKey(node int32, key types.Type) bool {
	T := &c.info.Types
	c.resolveNamed(key)
	if T.Comparable(key) {
		return true
	}
	if key != types.Invalid && T.HoldsBorrow(key) {
		return true // a view is no key, whatever it holds: see madeOfViews
	}
	if !c.typesDone {
		c.keysWait = append(c.keysWait, keyLater{node: node, key: key, file: c.file})
		return true
	}
	if c.namesRefused(node) || T.HoldsUnmade(key) && len(c.diags)+len(c.heldBack) > 0 {
		// Every type is known by now but one that was refused.
		return true
	}
	if p := c.paramWithoutEquality(key, 0); p != types.Invalid && T.ParamConstraint(p) == types.Invalid {
		// What is wrong with its constraint was said there.
		return true
	}
	d := diag.Diagnostic{
		Code:    diag.NotComparable,
		Message: "`" + c.typeName(key) + "` cannot be the key type of a map",
		Primary: diag.Label{Span: c.span(node), Text: "values of this type cannot be compared with `==`"},
		Notes:   []string{"a map finds an entry by comparing keys, so its key type must be comparable: slices and maps are not, and neither is a struct or array that holds one"},
	}
	if T.HoldsCell(key) && (!T.Mentions(key) || c.holdsOwnCell(key)) {
		// A key is hashed and compared, which reads it; a cell is not read.
		why, _ := c.noEquality(key)
		d.Notes = []string{"a map finds an entry by comparing keys, so its key type must be comparable", why[0]}
		d.Help = []string{"use as the key what tells two values apart and never changes, such as a name or a number"}
	}
	part := key
	if !T.IsShared(key) {
		part, _ = c.partWithoutEquality(key, "", 0)
	}
	if part != types.Invalid && T.IsPartial(part) {
		why, _ := c.noEquality(key)
		d.Notes = []string{"a map finds an entry by comparing keys, so its key type must be comparable", why[0]}
		d.Help = []string{"use as the key what tells two values apart, such as a name or a number"}
	}
	if part != types.Invalid && T.IsShared(part) {
		why, _ := c.noEquality(key)
		d.Notes = []string{"a map finds an entry by comparing keys, so its key type must be comparable", why[0]}
		d.Help = []string{"use as the key what tells two values apart, such as a name or a number"}
		if elem := T.Elem(part); part == key && T.Comparable(elem) {
			d.Help = []string{"to find an entry by the value that is shared, make the key type `" + c.typeName(elem) + "`, and write `*` before the shared value that is looked for"}
		}
	}
	if p := c.paramWithoutEquality(key, 0); p != types.Invalid && p != key && !c.neverCompared(key, 0) {
		// A key type made with a type parameter that may stand for a type without `==`.
		why, help := c.noEquality(key)
		d.Notes = []string{"a map finds an entry by comparing keys, so its key type must be comparable", why[0]}
		d.Help = help
	}
	if T.IsParam(key) {
		// What the parameter stands for is said by its constraint.
		name := c.typeName(key)
		d.Primary.Text = "`" + name + "` may stand for a type that cannot be compared with `==`"
		d.Notes = []string{"a map finds an entry by comparing keys, so its key type must be comparable; a type parameter is, when its constraint says so"}
		constraint := T.ParamConstraint(key)
		if decl := T.Decl(key); decl != 0 {
			label := diag.Label{Span: c.span(decl), Text: "`" + name + "` is declared here"}
			if constraint != types.Invalid {
				label.Text = "`" + name + "` is declared here, with the constraint `" + c.constraintName(constraint) + "`"
			}
			d.Related = []diag.Label{label}
		}
		d.Help = []string{"give `" + name + "` the constraint `comparable`" + c.howGiven(key)}
	}
	c.report(d)
	return false
}

// typeArgs reads the type arguments that a declaration with type parameters is given,
// and checks them: how many they are, and each against the constraint of its parameter.
// node is the name with its brackets, and args are the arguments, read as types.
//
// While declarations are still being resolved the check waits (see argCheck), and what
// is reported here is only an argument that is no type.
func (c *checker) typeArgs(g int32, node int32, args []int32) bool {
	_, ok := c.typeArgsOf(g, node, args)
	return ok
}

// typeArgsOf is typeArgs for one who needs the types that were given: it returns them
// as they were read, in the order of the list.
func (c *checker) typeArgsOf(g int32, node int32, args []int32) ([]types.Type, bool) {
	return c.typeArgsAfter(g, node, args, []types.Type{})
}

// typeArgsAfter is typeArgsOf for a method with type parameters of its own: lead holds
// the type arguments of its type, which come before those that the list writes.
func (c *checker) typeArgsAfter(g int32, node int32, args []int32, lead []types.Type) ([]types.Type, bool) {
	a := argCheck{g: g, node: node, args: args, given: types.CopyOf(lead), valid: true, lead: len(lead)}
	// A type argument is no part of the type that is given it: whether a type holds
	// itself through an instance is asked of the instance.
	outer := c.indirect
	c.indirect = 1
	for _, arg := range args {
		c.behind = arg
		t := c.typeExpr(arg)
		a.valid = a.valid && t != types.Invalid
		a.given = append(a.given, t)
	}
	c.indirect = outer
	if c.inPlaceOf != 0 {
		// Written in the declaration of an alias, which is checked where it stands.
		return a.given, a.valid
	}
	if !c.declsDone || c.unsettled > 0 {
		c.argsLater = append(c.argsLater, a)
		return a.given, a.valid
	}
	return a.given, c.checkTypeArgs(a)
}

// checkArgsLater checks the type arguments that typeArgs met too early.
func (c *checker) checkArgsLater() {
	for i := 0; i < len(c.argsLater); i++ {
		a := c.argsLater[i]
		c.from(a.node)
		c.checkTypeArgs(a)
	}
	c.argsLater = []argCheck{}
	c.checkInfersLater()
}

// checkTypeArgs checks type arguments that were read: their number, and each against
// the constraint of its parameter.
func (c *checker) checkTypeArgs(a argCheck) bool {
	T := &c.info.Types
	g, node, args, given, valid := a.g, a.node, a.args, a.given, a.valid
	c.typeParams(g)
	d := c.gdecls[g]
	if d.state != resolved {
		// Asked while its own list is read.
		return valid
	}
	if c.namesRefused(c.tree.Node(node).A) {
		return false
	}
	what, name := "function", d.name
	if d.isType {
		what = "type"
	}
	list := source.Span{Start: c.span(c.tree.Node(node).A).End, End: c.span(node).End}
	// What a list can write: the type parameters after those of the type of a method.
	own := len(d.params) - a.lead
	if len(args) > own || (d.isType && len(args) < own) {
		r := diag.Diagnostic{
			Code:    diag.TypeArgCount,
			Message: "`" + name + "` has " + counted(own, "type parameter") + ", but " + counted(len(args), "type argument") + " " + pick(len(args) == 1, "was", "were") + " given",
			Primary: diag.Label{Span: list, Text: "expected " + counted(own, "type argument")},
		}
		if a.lead > 0 {
			r.Message = "`" + name + "` has " + counted(own, "type parameter") + " of its own, but " + counted(len(args), "type argument") + " " + pick(len(args) == 1, "was", "were") + " given"
			r.Notes = []string{"the type parameters of the type of a method take their type arguments from the value that the method is called on; a list after the name of the method is for those that the method declares itself"}
		}
		if len(args) > own {
			r.Primary = diag.Label{Span: source.Span{Start: c.span(args[own]).Start, End: c.span(args[len(args)-1]).End}, Text: "unexpected"}
		} else {
			r.Notes = []string{"a " + what + " with type parameters is written with all of its type arguments wherever it is used as a type"}
		}
		if len(d.idents) > a.lead {
			r.Related = []diag.Label{{Span: source.Span{Start: c.span(d.idents[a.lead]).Start, End: c.span(d.idents[len(d.idents)-1]).End}, Text: "the type parameters of `" + name + "`"}}
		}
		c.report(r)
		return false
	}
	if !valid || c.namesRefused(node) {
		return false
	}
	params := []types.Type{}
	for i := range given {
		params = append(params, d.params[i])
	}
	for i, arg := range given {
		if i < a.lead {
			// Checked where the type of the receiver was written.
			continue
		}
		if c.opaqueArg(args[i-a.lead], arg, d, i, false) {
			valid = false
			continue
		}
		constraint := T.ParamConstraint(d.params[i])
		if constraint == types.Invalid {
			continue
		}
		constraint = T.Subst(constraint, params, given)
		if c.tooDeepType(args[i-a.lead]) {
			// The constraint names an instance that is made of the type argument.
			valid = false
			continue
		}
		if T.Mentions(constraint) && len(given) < len(d.params) {
			// It depends on a type argument that is left to be inferred.
			continue
		}
		if T.IsParam(arg) && T.ParamConstraint(arg) == types.Invalid {
			// What is wrong with its own constraint was said there.
			continue
		}
		c.complete(arg)
		if T.NumIMethods(constraint) > 0 {
			// The signatures of the methods are found when they are first needed.
			c.flaw(arg, constraint)
		}
		if u := T.Satisfies(arg, constraint); u.Kind != types.Met {
			if u.Kind == types.UnmetView && c.viewFits(d, i, constraint) == viewFits {
				continue
			}
			c.unsatisfied(args[i-a.lead], arg, constraint, u, d, i)
			valid = false
		}
	}
	return valid
}

// counted writes a number with what it counts: "1 type argument", "2 type arguments".
func counted(n int, what string) string {
	switch n {
	case 0:
		return "no " + what + "s"
	case 1:
		return "1 " + what
	}
	return strconv.Itoa(n) + " " + what + "s"
}

// unsatisfied reports a type argument that does not satisfy the constraint of its type
// parameter: the one thing that is missing.
func (c *checker) unsatisfied(node int32, arg types.Type, constraint types.Type, u types.Unmet, d genericDecl, at int) {
	T := &c.info.Types
	if T.GivenUp(arg) {
		// What is wrong with the type argument was reported where it is declared.
		return
	}
	if T.IsParam(arg) {
		// One type parameter that lacks what another asks for is one mistake, also
		// where a function writes the type that needs it more than once: in its
		// signature and again in its body.
		key := int64(arg)<<32 | int64(d.params[at])
		if c.unmetSaid[key] {
			return
		}
		c.unmetSaid[key] = true
	}
	name, param := c.typeName(arg), c.typeName(d.params[at])
	if u.Kind == types.UnmetView {
		why := "code that is written for every type may store the value in a struct, in a map or behind a pointer"
		switch c.viewFits(d, at, constraint) {
		case viewReturned:
			why = "a function that returns a view has a `from` clause, which says what the view borrows from, and the type of a function that `" + d.name + "` declares has none"
		case viewInMethods:
			why = "the methods of `" + d.name + "` are written for every type, and may store the value in a struct, in a map or behind a pointer"
		}
		help := []string{}
		if _, _, ok := c.cursorOf(arg); ok && !d.isType && c.info.TypeOf[c.strip(node)] == arg {
			help = append(help, "`*"+c.enclose(node)+"` is the value that the cursor is at, where that is what `"+d.name+"` works on")
		} else if !d.isType {
			help = append(help, "where nothing is kept, as in an adapter of a sequence, write a function for the view itself: one that has the type `"+name+"` where `"+d.name+"` has `"+param+"`")
		}
		c.viewRefused(c.span(node), arg, "`"+name+"` cannot be given for the type parameter `"+param+"` of `"+d.name+"`", why, help...)
		return
	}
	if u.Kind == types.UnmetShared {
		c.unsharedWanted(node, arg, d, at)
		return
	}
	declared := T.ParamConstraint(d.params[at])
	r := diag.Diagnostic{
		Code:    diag.UnsatisfiedConstraint,
		Message: "`" + name + "` does not satisfy `" + c.constraintName(declared) + "`",
		Primary: diag.Label{Span: c.span(node)},
		Related: []diag.Label{{Span: c.span(d.idents[at]), Text: "`" + param + "` is declared here, with the constraint `" + c.constraintName(declared) + "`"}},
		Notes:   []string{},
		Help:    []string{},
	}
	if constraint != declared {
		// The constraint names other type parameters: say what it is for these arguments.
		r.Notes = append(r.Notes, "with these type arguments, the constraint of `"+param+"` is `"+c.constraintName(constraint)+"`")
	}
	terms := T.Terms(constraint)
	isParam := T.IsParam(arg)
	own := types.Invalid
	if isParam {
		own = T.ParamConstraint(arg)
	}
	narrow := func(with string) {
		// A type parameter is a type argument when its own constraint says as much.
		r.Notes = append(r.Notes, "`"+name+"` is a type parameter: it stands for every type its own constraint admits, and `"+c.constraintName(declared)+"` refuses some of those")
		r.Help = append(r.Help, "give `"+name+"` "+with)
	}
	switch u.Kind {
	case types.UnmetResult:
		if p := T.MayBeResult(arg); p != types.Invalid {
			// A type parameter with the constraint `returnable`, or an optional of one.
			r.Primary.Text = "`" + c.typeName(p) + "` may stand for a result type, which may hold an error that nothing has handled"
			if decl := T.Decl(p); decl != 0 {
				r.Related = append(r.Related, diag.Label{Span: c.span(decl), Text: "`" + c.typeName(p) + "` is declared here, with the constraint " + c.asReturnable(p)})
			}
			may := pick(T.ConstraintFlags(constraint)&types.ConsUnshared != 0, "drop the value", "store the value in an interface value or drop it")
			r.Notes = append(r.Notes, "`returnable` admits result types such as `int ! error`, and no other constraint does: code written for `"+c.constraintName(declared)+"` may "+may+", and the error would be lost without a trace")
			r.Help = append(r.Help, "where `"+d.name+"` only moves the value on, declare `"+param+"` with `returnable` as well")
			if p == T.Underlying(arg) {
				// For an optional of the parameter the constraint asked for would
				// not fit the parameter, and nothing is offered in its place.
				r.Help = append(r.Help, "or give `"+c.typeName(p)+"` the constraint `"+c.constraintName(constraint)+"`"+c.inPlace(p))
			}
			break
		}
		r.Primary.Text = "a result may hold an error that nothing has handled"
		r.Notes = append(r.Notes, "a type parameter stands for the type of a value that is there; a result is handled first, with `or` or with `if v := ...`, and what it held has a type that can be given here")
		r.Notes = append(r.Notes, "the one constraint that admits result types is `returnable`: a "+pick(d.isType, "type", "function")+" with such a type parameter moves the value on, and never looks at it")
	case types.UnmetTerm:
		switch {
		case isParam && u.Open:
			r.Primary.Text = "`" + name + "` may stand for a type that is none of " + c.listTerms(terms)
			narrow("a constraint that lists types, such as `" + c.constraintName(constraint) + "`")
		case isParam:
			mark := ""
			if u.Term.Tilde {
				mark = "~"
			}
			r.Primary.Text = "`" + name + "` may stand for `" + mark + c.typeName(u.Term.Type) + "`, which is none of " + c.listTerms(terms)
			narrow("a constraint that lists no other types than " + c.listTerms(terms))
		default:
			r.Primary.Text = c.outside(name, terms)
			for _, term := range terms {
				if u := T.Underlying(arg); T.Kind(u) == types.KindFunc && T.IsMutating(u) && T.Mutating(term.Type) == u && term.Type != u {
					// The one word is what keeps it out.
					related, note := c.whyChanges(node)
					r.Related = append(r.Related, related...)
					r.Notes = append(r.Notes, "a `"+c.typeName(term.Type)+"` promises that a call changes nothing the function captured, and "+c.a(arg)+" does not")
					if note != "" {
						r.Notes = append(r.Notes, note)
					}
					break
				}
				if !term.Tilde && T.Underlying(arg) == term.Type && arg != term.Type {
					r.Notes = append(r.Notes, "the constraint lists `"+c.typeName(term.Type)+"` itself: a term written `~"+c.typeName(term.Type)+"` admits every type declared as "+c.a(term.Type)+", `"+name+"` among them")
					break
				}
			}
			if T.Under(arg) == types.KindEnum && T.Kind(arg) == types.KindNamed {
				r.Notes = append(r.Notes, "a closed enum is in no `~U` term: no other type has its members, and code written for `~U` makes values the enum does not list")
				r.Help = append(r.Help, "a constraint admits `"+name+"` where it lists it by name")
			}
		}
	case types.UnmetItself:
		r.Message = "`" + name + "` is a union, and the constraint `" + c.constraintName(declared) + "` means one of the types it lists"
		r.Primary.Text = c.outside(name, terms)
		r.Notes = append(r.Notes, "a type parameter stands for one type in the whole "+pick(d.isType, "type", "function")+": code written for `"+param+"` may add two values of it, and two values of a union may hold different members")
		r.Help = append(r.Help, "to take values of the union, declare them as `"+name+"` in `"+d.name+"`, in place of the type parameter `"+param+"`")
	case types.UnmetCleanup:
		term := "~" + c.typeName(u.Term.Type)
		r.Primary.Text = "`" + name + "` has a cleanup method, and `" + term + "` admits no such type"
		r.Notes = append(r.Notes, "code written for `"+term+"` copies its values and makes new ones, and "+c.a(arg)+" is never copied and never made in silence")
		r.Help = append(r.Help, "a constraint admits `"+name+"` where it lists it by name, as in `"+term+" | "+name+"`")
		if m, ok := c.cleanupOf(arg); ok {
			r.Related = append(r.Related, diag.Label{Span: m, Text: "the cleanup method of `" + name + "`"})
		}
	case types.UnmetOfC:
		term := "~" + c.typeName(u.Term.Type)
		r.Primary.Text = "`" + name + "` is a type of C, and `" + term + "` admits no such type"
		r.Notes = append(r.Notes, "the number under a type of C differs from one target to another: a term that admitted `"+name+"` by that number would admit it for one target and refuse it for the next")
		r.Help = append(r.Help, "a constraint admits `"+name+"` where it lists it by name, as in `"+term+" | "+name+"`", "or convert the value to `"+c.typeName(u.Term.Type)+"` where it is given, and give that type here")
	case types.UnmetComparable:
		r.Primary.Text = "`" + name + "` cannot be compared with `==`"
		if isParam {
			r.Primary.Text = "`" + name + "` may stand for a type that cannot be compared with `==`"
			narrow("the constraint `comparable`, alone or embedded in the interface that constrains it")
		} else {
			why, help := c.noEquality(arg)
			r.Notes = append(r.Notes, why...)
			if c.paramWithoutEquality(arg, 0) != types.Invalid && !c.neverCompared(arg, 0) {
				// The type is made with a type parameter, and the way out is its
				// constraint.
				r.Help = append(r.Help, help...)
			}
		}
	case types.UnmetCopyable:
		r.Primary.Text = "`" + name + "` is a move type"
		if isParam {
			r.Primary.Text = "`" + name + "` may stand for a move type"
			narrow("the constraint `copyable`, alone or embedded in the interface that constrains it")
		} else {
			r.Notes = append(r.Notes, T.WhyMoves(arg), "`copyable` admits the copy types: numbers, booleans, strings, and the arrays, structs, optionals and unions made of them alone")
		}
	case types.UnmetCloneable:
		r.Primary.Text = "`clone` does not accept " + c.a(arg)
		if isParam {
			r.Primary.Text = "`" + name + "` may stand for a type that `clone` does not accept"
			narrow("the constraint `cloneable`, alone or embedded in the interface that constrains it")
		} else {
			r.Notes = append(r.Notes, "`cloneable` admits what `clone` copies and holds no raw pointer: every type but one with a cleanup method or a `nocopy` field, a function value, an interface value, a cell, and a type that holds a raw pointer")
		}
	case types.UnmetRaw:
		r.Primary.Text = c.a(arg) + " holds a raw pointer"
		r.Notes = append(r.Notes, "`cloneable` admits no type that holds a raw pointer: a slice, a map or a struct of a `cloneable` type is cloned, and a raw pointer in what a value owns would be copied as the number it is, to point into the storage of the first value")
		if isParam {
			r.Primary.Text = "`" + name + "` may stand for a type that holds a raw pointer"
			narrow("the constraint `cloneable`, alone or embedded in the interface that constrains it; `copyable` admits raw pointers, which are copy types")
		} else {
			if T.Under(arg) == types.KindRaw {
				r.Help = append(r.Help, "`clone` of a raw pointer by itself needs no type parameter: it copies the pointer, as an assignment does")
			} else {
				r.Help = append(r.Help, "a type that holds a raw pointer knows what the pointer points at: give it a method that copies its values, and ask for that method in a constraint")
			}
		}
	case types.UnmetMethod:
		from := arg
		if isParam && own != types.Invalid {
			from = own
		}
		l := c.lack(from, constraint, u.Flaw)
		if l.told {
			return
		}
		if l.reason == "" {
			// What this version of cb does not do yet.
			r.Message += " in this version of cb: " + l.limit
		} else {
			r.Message += ": it " + l.reason
		}
		r.Primary.Text = "the type argument for `" + param + "`"
		r.Related = append(r.Related, l.related...)
		r.Notes = append(r.Notes, l.notes...)
		r.Help = append(r.Help, l.help...)
		r.Fixes = append(r.Fixes, l.fixes...)
		if isParam && u.Flaw.Kind == types.MethodMissing {
			r.Notes = append(r.Notes, "a type parameter has the methods that its constraint lists")
			r.Help = append(r.Help, "list the method in the constraint of `"+name+"`: `"+c.asked(u.Flaw.Asked)+"`")
		}
		if T.IsUnion(arg) && !isParam && u.Flaw.Kind == types.MethodMissing {
			r.Notes = append(r.Notes, "a union has the methods it lists: code written for `"+param+"` calls the method on a value of the union, whatever member it holds")
			if T.Kind(arg) == types.KindNamed {
				r.Help = append(r.Help, "when every member of `"+name+"` has the method, list it in `"+name+"` as `"+c.asked(u.Flaw.Asked)+"`")
			}
		}
	}
	c.report(r)
}

// outside says that a type is in none of the terms of a constraint.
func (c *checker) outside(name string, terms []types.Term) string {
	if len(terms) != 1 {
		return "`" + name + "` is none of " + c.listTerms(terms)
	}
	if terms[0].Tilde {
		return "`~" + c.typeName(terms[0].Type) + "` does not admit `" + name + "`"
	}
	return "`" + name + "` is not `" + c.typeName(terms[0].Type) + "`"
}

// takesNone reports type arguments given to a type that is declared without type
// parameters, and reads them, so that what is wrong in one of them is reported too.
// node is the name with its brackets.
func (c *checker) takesNone(node int32, args []int32) bool {
	n := c.tree.Node(node)
	if !c.namesType(n.A) {
		return false
	}
	outer := c.indirect
	c.indirect = 1
	for _, arg := range args {
		if c.namesOnly {
			// The list of a receiver: its entries would be names, not types.
			break
		}
		c.typeExpr(arg)
	}
	c.indirect = outer
	name := c.tree.Name(c.strip(n.A))
	o := c.info.Objects[c.lookup(name)]
	list := source.Span{Start: c.span(n.A).End, End: n.Span.End}
	d := diag.Diagnostic{
		Code:    diag.TypeArgCount,
		Message: "`" + name + "` takes no type arguments, but " + given(len(args)),
		Primary: diag.Label{Span: list, Text: "unexpected"},
		Notes:   []string{"a list in brackets gives type arguments to a type that is declared with type parameters, as `type " + o.Name + "[T any]` would be; `" + name + "` is declared without them"},
		Fixes:   []diag.Fix{{Span: list, Replacement: "", Text: "remove the brackets"}},
	}
	switch {
	case o.Type != types.Invalid && c.info.Types.IsParam(o.Type):
		d.Notes = []string{"a list in brackets gives type arguments to a type that is declared with type parameters; `" + name + "` is a type parameter, which stands for one type"}
		d.Related = []diag.Label{{Span: c.span(o.Ident), Text: "`" + name + "` is a type parameter"}}
	case o.Ident != 0:
		d.Related = []diag.Label{{Span: c.span(o.Ident), Text: "`" + name + "` is declared here, without type parameters"}}
	default:
		d.Notes = []string{"a list in brackets gives type arguments to a type that is declared with type parameters; `" + name + "` is a predeclared type, and has none"}
	}
	c.report(d)
	return true
}

// cleanupOf finds where a type declares its cleanup method.
func (c *checker) cleanupOf(t types.Type) (source.Span, bool) {
	sel := c.info.Types.Lookup(t, types.Cleanup)
	if sel.Kind != types.MethodSel || sel.Method.Func < 0 || int(sel.Method.Func) >= len(c.info.Funcs) {
		return source.Span{}, false
	}
	decl := c.info.Funcs[sel.Method.Func].Decl
	if decl == 0 {
		return source.Span{}, false
	}
	return c.span(c.tree.Node(decl).A), true
}
