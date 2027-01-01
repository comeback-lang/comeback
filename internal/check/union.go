package check

import (
	"strconv"
	"strings"

	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/syntax"
	"github.com/comeback-lang/comeback/internal/types"
)

// This file checks interface types that list member types, which are closed unions:
// their declaration, the type assertion `x.(T)` and the type switch.

// members lists the members of a union for a message: "`Circle`, `Square`".
func (c *checker) members(t types.Type) string {
	T := &c.info.Types
	names := []string{}
	for i := 0; i < T.NumMembers(t); i++ {
		names = append(names, "`"+c.typeName(T.Member(t, i))+"`")
	}
	return strings.Join(names, ", ")
}

// asked writes a method that an interface asks for: "Area() float64".
func (c *checker) asked(m types.IMethod) string {
	mode := ""
	switch m.Mode {
	case types.ModeInout:
		mode = "inout " + pick(m.Whole, "var ", "")
	case types.ModeSink:
		mode = "sink "
	}
	return mode + c.info.Types.Listed(m.Name, m.Sig)
}

// methodLine returns the first line of a method of a type that implements a method an
// interface asks for: the mode stands before the type of the receiver there.
func (c *checker) methodLine(t types.Type, m types.IMethod) string {
	mode := ""
	switch m.Mode {
	case types.ModeInout:
		mode = "inout " + pick(m.Whole, "var ", "")
	case types.ModeSink:
		mode = "sink "
	}
	return "func (x " + mode + c.typeName(c.declaring(t)) + ") " + c.info.Types.ListedOn(m.Name, m.Sig, "x", t)
}

// declaring returns the type whose declaration gives a type its methods: for an
// instance of a type with type parameters that is the type itself, since a method is
// declared for every instance at once.
func (c *checker) declaring(t types.Type) types.Type {
	if origin := c.info.Types.Origin(t); origin != types.Invalid {
		return origin
	}
	return t
}

// whereDeclared returns a method that an interface asks for as it is declared for the type t: with the
// type parameters of the declaration in place of those that t is an instance of. It says whether that
// is all, since where a method is declared no type parameter of the function being checked has a meaning.
func (c *checker) whereDeclared(t types.Type, m types.IMethod) (types.IMethod, bool) {
	T := &c.info.Types
	if c.depends == 0 || c.info.Objects[c.depends].Kind != ObjFunc || !T.Mentions(m.Sig) {
		return m, true
	}
	from, to := []types.Type{}, []types.Type{}
	own := T.TypeArgs(c.declaring(t))
	for i, arg := range T.TypeArgs(t) {
		if T.IsParam(arg) {
			from = append(from, arg)
			to = append(to, own[i])
		}
	}
	m.Sig = T.Subst(m.Sig, from, to)
	for _, p := range c.info.Funcs[c.info.Objects[c.depends].Func].TParams {
		mine := false
		for _, o := range own {
			mine = mine || o == p
		}
		if !mine && T.MentionsParam(m.Sig, p) {
			return m, false
		}
	}
	return m, true
}

// declaredOn names the type that a method of t is declared on, as a message says it.
func (c *checker) declaredOn(t types.Type) string {
	T := &c.info.Types
	if origin := T.Origin(t); origin != types.Invalid && origin != t {
		return "`" + T.Name(origin) + "`, for every instance of it"
	}
	return "`" + c.typeName(t) + "`"
}

// isInterface reports whether a type is an interface. That is said by its declaration
// alone, whatever the type arguments of an instance are, and by how the declaration is
// written where it was not read to its end: known is false then, and what the interface
// asks for cannot be read yet.
func (c *checker) isInterface(t types.Type) (is bool, known bool) {
	T := &c.info.Types
	if t == types.Invalid {
		return false, true
	}
	if T.Kind(t) != types.KindNamed || T.Decl(t) == 0 {
		return T.Under(t) == types.KindInterface, true
	}
	obj := c.info.Ref[c.tree.Node(T.Decl(t)).A]
	if obj == 0 {
		return T.Under(t) == types.KindInterface, true
	}
	if c.info.Objects[obj].state != resolved && !c.mayBeInterface(obj) {
		return false, true
	}
	c.resolveNamed(t)
	if state := c.info.Objects[obj].state; state != resolved {
		if state == unresolved || c.aroundList(obj) {
			// Its own list of type parameters leads here (see resolve), or it is a list that
			// what the interface is declared as leads to.
			c.inDoubt()
		}
		return true, false
	}
	u := c.shape(t)
	if u == types.Invalid && c.info.Objects[obj].Type != types.Invalid && c.mayBeInterface(obj) {
		c.inDoubt()
		return true, false
	}
	return T.Kind(u) == types.KindInterface, true
}

// shapeLater reports whether t is a declared type that nothing has asked for yet, and is
// no interface by what its declaration writes.
func (c *checker) shapeLater(t types.Type) bool {
	T := &c.info.Types
	if T.Kind(t) != types.KindNamed || T.Decl(t) == 0 {
		return false
	}
	obj := c.info.Ref[c.tree.Node(T.Decl(t)).A]
	return obj != 0 && c.info.Objects[obj].state == unresolved && !c.mayBeInterface(obj)
}

// mayBeInterface reports whether a declared type may be an interface, by what is written
// alone: its declaration writes one, or the name of a type that may be one, as `type Other
// Shape` does. A type of another package may be asked for at any time, since it holds none
// of this one, and counts as one that may be.
func (c *checker) mayBeInterface(obj int32) bool {
	seen := map[int32]bool{}
	for obj != 0 && !seen[obj] {
		seen[obj] = true
		o := c.info.Objects[obj]
		if o.Kind != ObjType {
			return false
		}
		if o.spec == 0 {
			return c.info.Types.Under(o.Type) == types.KindInterface
		}
		name := c.strip(c.tree.Node(o.spec).B)
		if n := c.tree.Node(name); n.Kind == syntax.NodeInstance || n.Kind == syntax.NodeIndex {
			name = c.strip(n.A)
		}
		switch c.tree.Node(name).Kind {
		case syntax.NodeInterfaceType, syntax.NodeSelector:
			return true
		case syntax.NodeIdent:
		default:
			return false
		}
		s := c.enterPackage(o.Ident)
		obj = c.lookup(c.tree.Name(name))
		c.leave(s)
	}
	return false
}

// interfaceType resolves an interface type: the methods it asks for, its own and those
// of the interfaces it embeds, and the member types it lists when it is a union.
func (c *checker) interfaceType(node int32) types.Type {
	T := &c.info.Types
	n := c.tree.Node(node)
	members := []types.Type{}
	at := []int32{}
	methods := []types.IMethod{}
	from := []int32{} // where each method comes from: its name, or the embedded type
	valid := true
	only := false
	lines := []termLine{}
	lists, twoLists := int32(0), false
	for i := 0; i < c.tree.ListLen(n.A); i++ {
		e := c.tree.ListAt(n.A, i)
		en := c.tree.Node(e)
		if en.Kind == syntax.NodeMethodSpec {
			name := c.tree.Name(en.A)
			if name == types.Cleanup {
				c.cleanupAsked(en.A)
				valid = false
				continue
			}
			mode := types.ModeDefault
			if en.Flag&syntax.FlagInout != 0 {
				// The method may change the value the interface value holds.
				mode = types.ModeInout
			}
			if en.Flag&syntax.FlagSink != 0 {
				// The method takes the value over: a call consumes the interface value.
				mode = types.ModeSink
			}
			fi := int32(len(c.info.Funcs))
			obj := c.add(Object{Kind: ObjFunc, Name: name, Ident: en.A, Func: fi})
			c.info.Funcs = append(c.info.Funcs, Func{Decl: e, Object: obj, Name: name, Abstract: true, Pkg: c.at, File: c.file})
			c.info.Ref[en.A] = obj
			c.signature(fi)
			switch {
			case name == "_":
				c.report(diag.Diagnostic{
					Code:    diag.BadInterface,
					Message: "a method of an interface needs a name",
					Primary: diag.Label{Span: c.span(en.A), Text: "`_` names nothing that could be called"},
				})
				valid = false
			case !c.sound(fi):
				valid = false
			case c.method(&methods, &from, types.IMethod{Name: name, Sig: c.info.Funcs[fi].Sig, Func: fi, Mode: mode, Whole: mode == types.ModeInout && en.Flag&syntax.FlagVar != 0, Pkg: c.at}, en.A, true):
			default:
				valid = false
			}
			continue
		}
		line := c.termLine(e, &methods, &from)
		valid = valid && line.valid
		only = only || line.only
		lines = append(lines, line)
	}
	if !only && c.inListLit[node] {
		// Written as the constraint of a type parameter: it is no type of values, so
		// lists on several lines are read as a constraint's are, and a type parameter
		// among them is reported as the term it is.
		listing := 0
		for _, line := range lines {
			if !line.listed {
				continue
			}
			listing++
			for _, r := range line.raw {
				only = only || T.IsParam(r.typ)
			}
		}
		only = only || listing > 1
	}
	if only {
		// A constraint: the types it admits are those that every line admits.
		return c.typeSet(node, methods, lines, valid)
	}
	for _, line := range lines {
		if !line.listed {
			continue
		}
		for _, r := range line.raw {
			if T := &c.info.Types; r.typ != types.Invalid && T.IsParam(r.typ) {
				name := c.typeName(r.typ)
				d := diag.Diagnostic{
					Code:    diag.BadUnionMember,
					Message: "the type parameter `" + name + "` is listed as a member of a union",
					Primary: diag.Label{Span: c.span(r.node), Text: "`" + name + "` stands for a type that is not known here"},
					Notes:   []string{"the members of a union are types that are told apart when the program runs: a type parameter may stand for another member of the list, for an interface or for a union, and then they could not be"},
					Help:    []string{"list a type that holds the value, such as a struct with one field of type `" + name + "`: that is a member of its own for every type `" + name + "` may stand for"},
				}
				if label, ok := c.declaredParam(r.typ); ok {
					d.Related = append(d.Related, label)
				}
				c.report(d)
				valid = false
				continue
			}
			members = append(members, r.typ)
			at = append(at, r.node)
		}
		if lists != 0 {
			c.report(diag.Diagnostic{
				Code:    diag.BadUnionMember,
				Message: "this interface lists its member types in two places",
				Primary: diag.Label{Span: c.span(line.node), Text: "a second list of members"},
				Related: []diag.Label{{Span: c.span(lists), Text: "the first list is here"}},
				Notes:   []string{"a union lists all of its members in one list, separated by `|`; the list may run over several lines when each line but the last ends in `|`"},
			})
			valid, twoLists = false, true
		} else {
			lists = line.node
		}
	}
	for i := 0; i < len(members) && !twoLists; i++ {
		for k := 0; k < i; k++ {
			if members[k] != members[i] {
				continue
			}
			d := diag.Diagnostic{
				Code:    diag.BadUnionMember,
				Message: "`" + c.typeName(members[i]) + "` is listed twice in this union",
				Primary: diag.Label{Span: c.span(at[i]), Text: "listed again here"},
				Related: []diag.Label{{Span: c.span(at[k]), Text: "first listed here"}},
				Notes:   []string{"the members of a union are different types, each listed once: the value says which of them it holds"},
			}
			if at[i] != at[k] {
				d.Fixes = []diag.Fix{{Span: c.memberSpan(at[i]), Replacement: "", Text: "remove the second one"}}
			}
			c.report(d)
			valid = false
			break
		}
	}
	if valid && len(members) > types.MaxMembers {
		limit := strconv.Itoa(types.MaxMembers)
		c.notYet(c.span(at[types.MaxMembers]), "unions with more than "+limit+" members", []string{"a union keeps one byte to say which member it holds, and this one lists " + strconv.Itoa(len(members)) + " members", "in place of a group of the members, list one struct that holds a smaller union of them"})
		valid = false
	}
	if !valid {
		return types.Invalid
	}
	if len(members) > 0 && c.inPlaceOf == 0 {
		// Whether a member is itself an interface, and whether every member has the
		// methods, is known once every type is resolved. An alias is asked for its own
		// reading, and not for each that is made in place of a use.
		c.unions = append(c.unions, node)
	}
	return T.Interface(methods, members)
}

// declaredElsewhere reports whether a declared type belongs to another package than
// the one being checked.
func (c *checker) declaredElsewhere(t types.Type) bool {
	obj := c.info.Ref[c.tree.Node(c.info.Types.Decl(t)).A]
	return obj != 0 && c.info.Objects[obj].Pkg != c.at
}

// aroundList reports whether a type that is being declared was begun before the list of
// type parameters that is being read. Its declaration names a type with that list, and
// needs nothing of the list: whether a type may be a type argument is asked later. So this
// is no circle, and the list is read again once the type is known.
func (c *checker) aroundList(obj int32) bool {
	for i := 0; i < c.listFrom && i < c.depth; i++ {
		if c.opened[i] == obj {
			return c.info.Objects[obj].state == resolving
		}
	}
	return false
}

// embedsItself reports an interface that stands alone on a line of an interface while
// its own declaration is still being checked: its methods are needed and not known.
func (c *checker) embedsItself(term int32) bool {
	ident := c.strip(term)
	if n := c.tree.Node(ident); n.Kind == syntax.NodeInstance || n.Kind == syntax.NodeIndex {
		ident = c.strip(n.A)
	}
	if c.tree.Node(ident).Kind != syntax.NodeIdent {
		return false
	}
	obj := c.lookup(c.tree.Name(ident))
	if obj == 0 {
		return false
	}
	o := c.info.Objects[obj]
	if o.Kind != ObjType || o.state != resolving || o.spec == 0 || c.tree.Node(c.strip(c.tree.Node(o.spec).B)).Kind != syntax.NodeInterfaceType {
		return false
	}
	c.info.Ref[ident] = obj
	if c.aroundList(obj) {
		c.inDoubt()
	}
	c.report(diag.Diagnostic{
		Code:    diag.BadInterface,
		Message: "interface `" + o.Name + "` embeds itself",
		Primary: diag.Label{Span: c.span(term), Text: "the methods of `" + o.Name + "` are needed here, and they are still being listed"},
		Related: []diag.Label{{Span: c.span(o.Ident), Text: "`" + o.Name + "` is declared here"}},
		Notes:   []string{"an embedded interface gives its methods to the interface that embeds it, so an interface cannot embed itself, directly or through another"},
	})
	return true
}

// method adds a method to the list of those an interface asks for. where is the name of
// the method, or the embedded interface it comes from. An interface may get a method
// twice through the interfaces it embeds, when both ask for the same signature.
func (c *checker) method(methods *[]types.IMethod, from *[]int32, m types.IMethod, where int32, own bool) bool {
	list, origin := *methods, *from
	for i, have := range list {
		if have.Name != m.Name || (!types.Exported(m.Name) && have.Pkg != m.Pkg) {
			// Another name, or the same spelling as the name of another package:
			// a name that is not exported belongs to the package that wrote it.
			continue
		}
		first := "first listed here"
		if c.tree.Node(origin[i]).Kind != syntax.NodeIdent || c.info.Ref[origin[i]] == 0 || c.info.Objects[c.info.Ref[origin[i]]].Kind != ObjFunc {
			first = "`" + c.text(origin[i]) + "` asks for `" + c.asked(have) + "`"
		}
		switch {
		case have.Sig == m.Sig && have.Mode == m.Mode && (!own || first != "first listed here"):
			// Through an embedded interface a method may arrive a second time, in
			// either order of the lines; only two lines of the interface itself that
			// name one method are a mistake.
			return true
		case have.Sig == m.Sig && have.Mode == m.Mode:
			d := diag.Diagnostic{
				Code:    diag.BadInterface,
				Message: "this interface lists the method `" + m.Name + "` twice",
				Primary: diag.Label{Span: c.span(where), Text: "listed again here"},
				Related: []diag.Label{{Span: c.span(origin[i]), Text: first}},
				Notes:   []string{"an interface asks for each method once"},
				Help:    []string{"remove one of the two"},
			}
			if spec := c.info.Funcs[m.Func].Decl; spec != 0 && c.lineOf(spec) != c.span(spec) {
				d.Help = []string{}
				d.Fixes = []diag.Fix{{Span: c.lineOf(spec), Replacement: "", Text: "remove the second one"}}
			}
			c.report(d)
			return false
		}
		d := diag.Diagnostic{
			Code:    diag.BadInterface,
			Message: "this interface asks for the method `" + m.Name + "` with two signatures",
			Primary: diag.Label{Span: c.span(where), Text: "here it is `" + c.asked(m) + "`"},
			Related: []diag.Label{{Span: c.span(origin[i]), Text: first}},
			Notes:   []string{"a type has one method of each name, so no type could implement both"},
		}
		if !own {
			d.Primary.Text = "`" + c.text(where) + "` asks for `" + c.asked(m) + "`"
		}
		if T := &c.info.Types; have.Mode == m.Mode && T.SameButWhole(have.Sig, m.Sig) {
			// A type may implement both: one whose method takes `inout` where either
			// of the two lists `inout var`. The interface still has to say which of
			// the two a call through it makes.
			d.Notes = []string{
				"the two differ only in a parameter that one takes by `inout var` and the other by `inout`, and an interface asks for each method in one way: a call through it lends either the variable itself or a value where it is",
				"a method that takes the parameter by `inout` implements both of the two",
			}
			if !own && first != "first listed here" {
				keep, other := "", ""
				switch {
				case T.WidensWhole(have.Sig, m.Sig):
					keep, other = c.text(origin[i]), c.text(where)
				case T.WidensWhole(m.Sig, have.Sig):
					keep, other = c.text(where), c.text(origin[i])
				}
				if keep != "" {
					d.Help = []string{"embed `" + keep + "` alone: every type that implements it implements `" + other + "` too, and a value of this interface is then stored where `" + other + "` is asked for"}
				}
			}
		}
		c.report(d)
		return false
	}
	list = append(list, m)
	origin = append(origin, where)
	*methods, *from = list, origin
	return true
}

// memberSpan returns what a fix removes to take one member out of a union: the type
// and the `|` before it.
func (c *checker) memberSpan(term int32) source.Span {
	span := c.span(term)
	text := c.tree.File.Text
	start := span.Start
	for start > 0 && (text[start-1] == ' ' || text[start-1] == '\t' || text[start-1] == '\n') {
		start--
	}
	if start > 0 && text[start-1] == '|' {
		start--
		for start > 0 && (text[start-1] == ' ' || text[start-1] == '\t') {
			start--
		}
		return source.Span{Start: start, End: span.End}
	}
	return span
}

// apart names what a result, or an optional of one, is made of, as members of a
// union: "`int | string`".
func (c *checker) apart(t types.Type) string {
	T := &c.info.Types
	for T.Under(t) == types.KindOptional {
		t = T.Elem(t)
	}
	parts := []string{}
	if v := T.Value(t); v != types.Invalid && T.Kind(v) != types.KindTuple {
		parts = append(parts, c.typeName(v))
	}
	parts = append(parts, c.typeName(T.Err(t)))
	return "`" + strings.Join(parts, " | ") + "`"
}

// checkUnions checks what could not be known when an interface type was met: that no
// member of a union is an interface, that every member has the methods the union lists,
// and that the results of the methods an interface asks for tell value and error
// apart. It runs when every type is resolved.
func (c *checker) checkUnions() {
	T := &c.info.Types
	for _, node := range c.unions {
		if c.namesRefused(node) {
			continue
		}
		c.from(node)
		n := c.tree.Node(node)
		union := c.info.TypeOf[node]
		where := map[types.Type]int32{}
		for i := 0; i < c.tree.ListLen(n.A); i++ {
			en := c.tree.Node(c.tree.ListAt(n.A, i))
			if en.Kind != syntax.NodeUnion {
				continue
			}
			for k := 0; k < c.tree.ListLen(en.A); k++ {
				term := c.tree.ListAt(en.A, k)
				t := c.info.TypeOf[term]
				if t == types.Invalid {
					continue
				}
				if c.embedded[term] {
					for m := 0; m < T.NumMembers(t); m++ {
						where[T.Member(t, m)] = term
					}
					continue
				}
				where[t] = term
				if p := T.MayBeResult(t); p != types.Invalid {
					// An optional of a type parameter that may stand for a result.
					union = types.Invalid
					d := diag.Diagnostic{
						Code:    diag.BadUnionMember,
						Message: "`" + c.typeName(t) + "` may hold an error, and a member of a union cannot",
						Primary: diag.Label{Span: c.span(term), Text: "this member is " + c.a(t) + ", and `" + c.typeName(p) + "` may stand for a result type"},
						Notes: []string{
							"a result is handled where it is made; inside a union it would travel on as one more member, and in an interface value the union is stored in, the error would be forgotten without a word",
						},
						Help: []string{"give `" + c.typeName(p) + "` the constraint `any`: it then stands for no result type"},
					}
					if decl := T.Decl(p); decl != 0 {
						d.Related = []diag.Label{{Span: c.span(decl), Text: "`" + c.typeName(p) + "` is declared here, with the constraint " + c.asReturnable(p)}}
					}
					c.report(d)
					continue
				}
				if T.CarriesError(t) {
					// A union is stored in an interface as the member it holds, and a
					// result is never stored in one: the error would be forgotten there.
					union = types.Invalid
					c.report(diag.Diagnostic{
						Code:    diag.BadUnionMember,
						Message: "`" + c.typeName(t) + "` may hold an error, and a member of a union cannot",
						Primary: diag.Label{Span: c.span(term), Text: "this member is " + c.a(t)},
						Notes: []string{
							"a result is handled where it is made; inside a union it would travel on as one more member, and in an interface value the union is stored in, the error would be forgotten without a word",
						},
						Help: []string{"list the value and the error as two members: " + c.apart(t)},
					})
					continue
				}
				if T.Under(t) != types.KindInterface {
					continue
				}
				union = types.Invalid
				d := diag.Diagnostic{
					Code:    diag.BadUnionMember,
					Message: "`" + c.typeName(t) + "` is an interface, and a member of a union cannot be one",
					Primary: diag.Label{Span: c.span(term), Text: "this member is an interface"},
					Notes:   []string{"a union is stored as a tag that says which member it holds, and the member itself; an interface is not one type but any type that implements it"},
				}
				if T.IsUnion(t) {
					d.Message = "`" + c.typeName(t) + "` is a union, and a member of a union cannot be one"
					d.Primary.Text = "this member is a union"
					d.Help = []string{"list its members here: " + c.members(t)}
				}
				c.report(d)
			}
		}
		if union == types.Invalid {
			continue
		}
		for i := 0; i < T.NumMembers(union); i++ {
			member := T.Member(union, i)
			f := c.flaw(member, union)
			if f.Kind == types.NoFlaw {
				continue
			}
			asks := union
			if named, found := c.namedAs[node]; found {
				// The messages name the union as its declaration does.
				asks = named
			}
			l := c.lack(member, asks, f)
			if l.told {
				continue
			}
			at := n.Span
			if term, found := where[member]; found {
				at = c.span(term)
			}
			notes := []string{"a method that a union lists can be called on its values, whichever member they hold; so every member has to implement it"}
			notes = append(notes, l.notes...)
			c.report(diag.Diagnostic{
				Code:    l.code,
				Message: "`" + c.typeName(member) + "` is listed as a member of this union and " + l.reason,
				Primary: diag.Label{Span: at, Text: "every member needs the method `" + f.Asked.Name + "`"},
				Related: l.related,
				Notes:   notes,
				Help:    l.help,
				Fixes:   l.fixes,
			})
		}
	}
	c.unions = []int32{}
	for _, r := range c.pairs {
		c.distinct(r.value, r.err, r.valueNode, r.errNode)
	}
	c.pairs = []resultPair{}
}

// ---- Implementing an interface

// flaw finds what keeps a type from implementing an interface: the first method the
// interface asks for that the type does not have as asked.
func (c *checker) flaw(v types.Type, iface types.Type) types.Flaw {
	T := &c.info.Types
	c.complete(v)
	if T.IsShared(v) {
		c.complete(T.Elem(T.Underlying(v)))
	}
	c.resolveNamed(iface)
	for i := 0; i < T.NumIMethods(iface); i++ {
		// The signature of a method is found when it is first needed.
		if sel := T.MethodOf(v, T.IMethod(iface, i).Name, T.IMethod(iface, i).Pkg); sel.Kind == types.MethodSel {
			c.resolve(c.info.Funcs[sel.Method.Func].Object)
		}
		if T.IsUnion(v) {
			// A union may get the method from every one of its members.
			for m := 0; m < T.NumMembers(v); m++ {
				c.complete(T.Member(v, m))
				if sel := T.LookupFrom(T.Member(v, m), T.IMethod(iface, i).Name, T.IMethod(iface, i).Pkg); sel.Kind == types.MethodSel {
					c.resolve(c.info.Funcs[sel.Method.Func].Object)
				}
			}
		}
	}
	return T.Implements(v, iface)
}

// lack is what a message says about a type that does not implement an interface.
type lack struct {
	code    string
	reason  string // follows the name of the type: "has no method `Area`"
	limit   string // set when the type would implement the interface but for a limit of this version: what the limit is about
	related []diag.Label
	notes   []string
	help    []string
	fixes   []diag.Fix
	told    bool // the clause of one of the two signatures was refused, and nothing more is said
}

// sharedMethods says which methods a shared value has.
const sharedMethods = "a shared value has no methods of its own: it implements an interface with those of the value it leads to"

// lack puts a flaw into words.
func (c *checker) lack(v types.Type, iface types.Type, f types.Flaw) lack {
	T := &c.info.Types
	name := f.Asked.Name
	if f.Member != types.Invalid {
		// A union that does not list the method: one of its members is what lacks it.
		member := f.Member
		f.Member = types.Invalid
		l := c.lack(member, iface, f)
		l.reason = "has the member `" + c.typeName(member) + "`, which " + l.reason
		if l.limit != "" {
			l.limit = "the method `" + name + "` of its member `" + c.typeName(member) + "`" + strings.TrimPrefix(l.limit, "its method `"+name+"`")
		}
		if decl := T.Decl(v); decl != 0 {
			l.related = append(l.related, diag.Label{Span: c.span(c.tree.Node(decl).A), Text: "`" + c.typeName(v) + "` is declared here, and does not list `" + name + "` itself"})
		}
		l.notes = append(l.notes, "a union is stored in an interface as the member it holds, so it fits when it lists the methods the interface asks for, or when every one of its members has them")
		return l
	}
	l := lack{code: diag.DoesNotImplement, related: []diag.Label{}, notes: []string{}, help: []string{}, fixes: []diag.Fix{}}
	if p := T.MayBeResult(v); f.Kind == types.HoldsError && p != types.Invalid {
		// A type parameter with the constraint `returnable`, or an optional of one.
		l.reason = "may stand for a result type, which may hold an error that nothing has handled"
		if v != p {
			l.reason = "may hold a result, with an error that nothing has handled"
		}
		if decl := T.Decl(p); decl != 0 {
			l.related = append(l.related, diag.Label{Span: c.span(decl), Text: "`" + c.typeName(p) + "` is declared here, with the constraint " + c.asReturnable(p)})
		}
		l.notes = append(l.notes, "`returnable` admits result types such as `int ! error`; an interface value holds a value that is there, and a result stored in one would look like any other value")
		l.help = append(l.help, "where the value has to be stored in an interface value, give `"+c.typeName(p)+"` the constraint `any`: it then stands for no result type")
		return l
	}
	if f.Kind == types.HoldsError {
		l.reason = "may hold an error that nothing has handled"
		l.notes = append(l.notes, "an interface value holds a value that is there; a result is handled first, with `or` or with `if v := ...`, and what it held is stored")
		return l
	}
	if decl := c.info.Funcs[f.Asked.Func].Decl; decl != 0 {
		l.related = append(l.related, diag.Label{Span: c.span(decl), Text: "the interface asks for `" + c.asked(f.Asked) + "`"})
	} else {
		l.notes = append(l.notes, "`"+c.typeName(iface)+"` asks for `"+c.asked(f.Asked)+"`")
	}
	own := func() []diag.Label {
		// Where the type declares the method it has.
		if f.Found.Promoted() {
			return c.listsPromoted(f.Found, f.Asked)
		}
		if f.Found.Kind != types.MethodSel && f.Found.Kind != types.SinkNotPromoted {
			return []diag.Label{}
		}
		have := c.info.Funcs[f.Found.Method.Func]
		decl := c.tree.Node(have.Decl)
		// The signature as the type has it: for an instance of a type, with its
		// type arguments in place.
		sig := have.Sig
		if f.Found.Kind == types.MethodSel {
			sig = c.methodSig(f.Found)
		}
		on := receiverName
		if have.Recv != 0 && c.info.Objects[have.Recv].Name != "" {
			on = c.info.Objects[have.Recv].Name
		}
		text := "`" + c.typeName(f.Found.Recv) + "` has `" + T.ListedOn(c.tree.Text(decl.A), sig, on, f.Found.Recv) + "`"
		return []diag.Label{{Span: source.Span{Start: c.span(decl.A).Start, End: c.span(decl.B).End}, Text: text}}
	}
	if T.IsShared(v) {
		// The methods it lacks, or has in another way, are those of the value it leads to.
		if f.Kind != types.MethodNotShared && f.Kind != types.SharedDynamic {
			l.notes = append(l.notes, sharedMethods)
		}
		v = T.Elem(T.Underlying(v))
	}
	switch f.Kind {
	case types.MethodNotShared:
		mode := pick(f.Found.Method.Mode == types.ModeSink, "sink", "inout"+pick(f.Found.Method.Whole, " var", ""))
		l.reason = "shares a value whose method `" + name + "` " + pick(mode == "sink", "takes its receiver over", "changes its receiver")
		related := own()
		related = append(related, l.related...)
		l.related = related
		l.notes = append(l.notes, sharedMethods+", where they only read their receiver")
	case types.SharedDynamic:
		l.limit = "its method `" + name + "` is one of " + c.a(v) + ", which " + pick(T.IsInterface(v), "is an interface", "may stand for an interface type")
		l.help = append(l.help, "lend what is shared: write `*` before the value where a parameter in the default mode takes it")
		if T.IsInterface(v) {
			l.help = append(l.help, "to keep it, declare what keeps it as "+c.a(T.Shared(v))+", whose methods are called as before; or share the value and not the interface value that holds it: a `shared T` is stored in "+c.a(v)+" where `T` has the methods")
		}
	case types.MethodMissing:
		l.reason = "has no method `" + name + "`"
		similar, found := closest(name, T.Names(v, f.Asked.Pkg))
		switch {
		case found:
			l.help = append(l.help, "`"+c.typeName(v)+"` has `"+similar+"`; a method implements another only under exactly the same name, capital letters included")
		case T.IsInterface(v):
		case c.wraps(v):
			l.notes = append(l.notes, "an optional or a result has no methods of its own; what it holds is taken out first, with `or` or with `if v := ...`")
		case T.Kind(v) == types.KindNamed && T.Decl(v) != 0 && c.declaredElsewhere(v):
			l.notes = append(l.notes, "`"+c.typeName(v)+"` is a type of another package, and its methods are declared there")
		case T.Kind(v) == types.KindNamed && T.Decl(v) != 0:
			asked, says := c.whereDeclared(v, f.Asked)
			if !says {
				l.help = append(l.help, "a method of `"+c.typeName(c.declaring(v))+"` cannot name a type parameter of this function: only a type with a type parameter that stands for the same type can have `"+c.asked(f.Asked)+"` for all of them")
				break
			}
			l.help = append(l.help, "declare the method on "+c.declaredOn(v)+": `"+c.methodLine(v, asked)+" { ... }`")
		case T.Under(v) == types.KindPointer:
			l.notes = append(l.notes, "a pointer has no methods of its own: the methods of `"+c.typeName(T.Elem(v))+"` are called through it, and it is what the pointer owns that implements an interface")
			if sel := T.LookupFrom(T.Elem(v), name, f.Asked.Pkg); sel.Kind == types.MethodSel || sel.Kind == types.InterfaceSel {
				l.help = append(l.help, "pass what the pointer owns: write `*` before the value")
			}
		case T.IsParam(v):
			l.notes = append(l.notes, "a value of the type parameter `"+c.typeName(v)+"` has the methods its constraint lists, and no others: the function is checked once, for every type it may stand for")
			l.help = append(l.help, "list `"+name+"` in the constraint of `"+c.typeName(v)+"`, as the interface asks for it")
		default:
			l.notes = append(l.notes, "`"+c.typeName(v)+"` has no methods: only a type that the program declares with `type` can have them")
		}
	case types.MethodIsField:
		l.reason = "has a field `" + name + "`, where the interface asks for a method"
	case types.MethodAmbiguous:
		l.reason = "gets `" + name + "` from more than one embedded field, so it has no `" + name + "` of its own"
		c.ownMethod(&l, v, f.Asked, "declare the method on ")
	case types.MethodOfOtherPackage:
		asks := c.info.Packages[f.Asked.Pkg]
		l.reason = "has a method `" + name + "` of its own package, which is not the `" + name + "` that package `" + asks.Name + "` asks for"
		if has := f.Found.Pkg; has >= 0 && int(has) < len(c.info.Packages) && T.Kind(v) == types.KindNamed && T.Package(v) != has {
			// The method came with an embedded field of another package.
			l.reason = "has a method `" + name + "` that belongs to package `" + c.info.Packages[has].Name + "`, which is not the `" + name + "` that package `" + asks.Name + "` asks for"
		}
		related := own()
		related = append(related, l.related...)
		l.related = related
		l.notes = append(l.notes, "a method whose name starts with a lower case letter belongs to its package, so an interface that lists one can be implemented inside `"+asks.Path+"` only")
		if f.Asked.Pkg == c.at {
			l.help = append(l.help, "declare `"+name+"` on a type of this package, or export the method in the interface and in the type")
		} else {
			l.help = append(l.help, "use a type that package `"+asks.Name+"` offers for this, or export the method in the interface and in the type")
		}
	case types.MethodDiffers:
		if c.clauseLack(&l, v, iface, f) {
			break
		}
		l.reason = "has the method `" + name + "` with another signature"
		declared := f.Found.Kind == types.MethodSel && !f.Found.Promoted() // and not listed by an interface type that v embeds
		if f.Found.Promoted() {
			l.reason = "gets the method `" + name + "` from its embedded field `" + c.wayTo(v, f.Found) + "`, with another signature"
			c.ownMethod(&l, v, f.Asked, hidesPromoted)
		}
		related := own()
		related = append(related, l.related...)
		l.related = related
		if T.IsInterface(v) {
			l.notes = append(l.notes, "`"+c.typeName(v)+"` asks for `"+T.Listed(name, f.Have)+"`")
		} else if declared && f.Found.Method.Func >= 0 {
			if !c.namedShared(&l.notes, c.tree.Node(c.info.Funcs[f.Found.Method.Func].Decl).B) {
				c.sharedListed(&l.notes, f.Have, f.Asked.Sig)
				c.onceListed(&l, f.Asked.Name, f.Have, f.Asked.Sig)
			}
		}
		if at := T.WholeLost(f.Have, f.Asked.Sig); at >= 0 {
			// The one difference is a parameter that the method takes as the
			// caller's variable and the interface lists without the word.
			param := "parameter " + strconv.Itoa(at+1)
			if words := []string{"its first parameter", "its second parameter", "its third parameter", "its fourth parameter"}; at < len(words) {
				param = words[at]
			}
			if declared {
				if ps := c.info.Funcs[f.Found.Method.Func].Params; at < len(ps) && c.info.Objects[ps[at]].Name != "" && c.info.Objects[ps[at]].Name != "_" {
					param = "`" + c.info.Objects[ps[at]].Name + "`"
				}
			}
			pt := T.At(f.Have, at)
			may, could, never := "a window, or a slice that another variable owns", "grow it", "never grows "+param+" and never gives it another slice"
			if T.IsDynamic(pt) {
				may, could, never = "a value of any type that implements `"+c.typeName(pt)+"`, where it is", "store a value of another type there", "never gives "+param+" another value as a whole"
			}
			if T.CalledUnder(pt) {
				may, could, never = "a function value that is not the caller's to replace, as one that borrows", "put another function value in its place", "never gives "+param+" another function value"
			}
			l.notes = append(l.notes, "`"+name+"` takes "+param+" by `inout var`, as the caller's variable, and the interface lists it by `inout`: who calls the method through the interface may lend "+may+", and a method that takes `inout var` could "+could)
			l.notes = append(l.notes, "the other way round is accepted: a method that takes a parameter by `inout` implements one that is listed with `inout var`, since the caller then lends more than the method needs")
			if declared {
				// The word may be written in the method, or come from a type
				// parameter of its type that stands for a slice, an interface type or a
				// function type.
				decl := c.info.Funcs[f.Found.Method.Func]
				c.resolve(decl.Object)
				decl = c.info.Funcs[f.Found.Method.Func]
				if decl.Sig != types.Invalid && at < T.Count(decl.Sig) && !T.ParamWhole(decl.Sig, at) {
					written := T.At(decl.Sig, at)
					l.notes = append(l.notes, "the method declares "+param+" `inout "+c.typeName(written)+"`, which is the caller's variable for every type `"+c.typeName(written)+"` may stand for: here it stands for `"+c.typeName(pt)+"`, where that is what `inout var` says")
				} else {
					l.help = append(l.help, "if `"+name+"` "+never+", declare the parameter `inout` there, without `var`")
				}
			}
		}
		if declared {
			if sig := c.methodSig(f.Found); sig != f.Asked.Sig && c.typeName(sig) == c.typeName(f.Asked.Sig) && (T.HoldsReading(sig) || T.HoldsReading(f.Asked.Sig)) {
				l.notes = append(l.notes,
					"the two signatures are written alike, and they are two types: in one of them a function type has a parameter that the function only reads and never calls, and in the other the function may call it",
					"a function type gets such a parameter from a declaration with type parameters that writes the parameter with a type parameter: code that is written for every type calls no value of such a type; no type that a program writes says so",
				)
			}
		}
	case types.MethodHasTypeParams:
		l.reason = "has the method `" + name + "` with type parameters of its own, and such a method implements no method of an interface"
		method := c.info.Funcs[f.Found.Method.Func]
		related := []diag.Label{{Span: c.span(c.tree.Node(method.Decl).A), Text: "`" + name + "` is declared with type parameters of its own here"}}
		related = append(related, l.related...)
		l.related = related
		l.notes = append(l.notes, "a method with type parameters of its own is one method for each list of type arguments, and a call through an interface value has no list to say which of them it reaches")
		l.help = append(l.help, "give `"+c.typeName(v)+"` a method `"+name+"` without type parameters of its own, written for the types that `"+c.typeName(iface)+"` asks for; it may call the one that has them")
	case types.MethodUnsafe:
		l.reason = "has the method `" + name + "` as an `unsafe func`, which implements no method of an interface"
		related := c.declaredUnsafe(f.Found.Method.Func)
		related = append(related, l.related...)
		l.related = related
		l.notes = append(l.notes, "only an `unsafe` block may call an `unsafe func`, and a call through an interface value does not know which method it reaches: no block would answer for it")
		l.help = append(l.help, "if every call of `"+name+"` is safe, declare it without the word `unsafe` and keep what it does through raw pointers in `unsafe` blocks inside it", "otherwise have the interface ask for another method, one that `"+c.typeName(v)+"` declares without `unsafe`: it checks what it is given and then makes the call in a block")
	case types.MethodChanges:
		if f.Found.Kind != types.InterfaceSel || f.Found.Promoted() {
			return c.lackChanges(l, v, iface, f)
		}
		if f.Found.Asked.Mode <= f.Asked.Mode {
			// An interface whose method may grow the value, stored in one that lends
			// the value as a window.
			want := f.Asked
			want.Mode, want.Whole = types.ModeInout, true
			l.reason = "asks for `" + c.asked(f.Found.Asked) + "`, which may grow the value, and `" + c.typeName(iface) + "` lists `" + name + "` as `inout`, which may not"
			if decl := c.info.Funcs[f.Found.Asked.Func].Decl; decl != 0 {
				related := []diag.Label{{Span: c.span(decl), Text: "`" + c.typeName(v) + "` lists the method as `inout var`"}}
				related = append(related, l.related...)
				l.related = related
			}
			l.notes = append(l.notes, wholeNote)
			l.help = append(l.help, "list the method as `"+c.asked(want)+"` in `"+c.typeName(iface)+"`")
			return l
		}
		// An interface whose method may change the value, stored in one that only
		// grants reading.
		does, listed := "may change the value", "inout"+pick(f.Found.Asked.Whole, " var", "")
		grants := "only lets `" + name + "` read it"
		if f.Found.Asked.Mode == types.ModeSink {
			// An interface whose method takes the value over, stored in one that
			// grants less.
			does, listed = "takes the value over", "sink"
			if f.Asked.Mode == types.ModeInout {
				grants = "lets `" + name + "` change it, and not take it over"
			}
		}
		l.reason = "asks for `" + c.asked(f.Found.Asked) + "`, which " + does + ", and `" + c.typeName(iface) + "` " + grants
		if decl := c.info.Funcs[f.Found.Asked.Func].Decl; decl != 0 {
			related := []diag.Label{{Span: c.span(decl), Text: "`" + c.typeName(v) + "` lists the method as `" + listed + "`"}}
			related = append(related, l.related...)
			l.related = related
		}
		want := f.Asked
		want.Mode, want.Whole = f.Found.Asked.Mode, f.Found.Asked.Whole
		l.notes = append(l.notes, "an interface grants each method what it may do to the value: a method listed as `sink M()` may take it over, one listed as `inout M()` may change it, and one listed without a mode only reads it; a value fits when its methods ask for no more than the interface grants")
		l.help = append(l.help, "list the method as `"+c.asked(want)+"` in `"+c.typeName(iface)+"`")
	}
	return l
}

// lendersOf names what the result of a method borrows from, by each name of its clause: see
// lenderOf.
func (c *checker) lendersOf(fi int32, sig types.Type, counted bool) string {
	names := []string{}
	for _, named := range c.info.Types.Sources(sig) {
		names = append(names, c.lenderOf(fi, named, counted))
	}
	return list(names)
}

// lenderOf names one value that the result of a method borrows from: of the declared method fi, or of one
// that an interface lists. counted is set to say which parameter it is,
// where the name alone would say too little.
func (c *checker) lenderOf(fi int32, named types.Source, counted bool) string {
	from := named.At
	f := c.info.Funcs[fi]
	name, what, obj := "", "the value that it is called on", int32(0)
	if from >= 0 {
		what = "its " + c.ordinalOf(from)
		if from < len(f.Params) {
			obj = f.Params[from]
		}
	} else if !f.Abstract && f.Recv != 0 {
		what, obj = "its receiver", f.Recv
	}
	if obj != 0 {
		name = c.info.Objects[obj].Name
	}
	fields := c.info.Types.PathText(c.info.Objects[obj].Type, named.Path)
	switch {
	case name == "" || name == "_":
		if fields != "" {
			return "the field `" + strings.TrimPrefix(fields, ".") + "` of " + what
		}
		return what
	case from < 0 && fields == "":
		return what + " `" + name + "`"
	}
	return pick(counted, what+" ", "") + "`" + pick(named.Self, "&", "") + name + fields + "`"
}

// ownFunc reports whether a function is declared in the package that is being checked, where a
// fix may change what it says.
func (c *checker) ownFunc(fi int32) bool {
	f := c.info.Funcs[fi]
	return f.Decl != 0 && f.Pkg == c.at
}

// clauseLack puts into words that what a method returns borrows in another way than the
// interface lists, where the two signatures are the same in everything else. It returns false
// where they differ in more.
func (c *checker) clauseLack(l *lack, v types.Type, iface types.Type, f types.Flaw) bool {
	T := &c.info.Types
	name := "`" + f.Asked.Name + "`"
	have, asked := f.Have, f.Asked.Sig
	if T.SameLending(have, asked) || T.Owning(have) != T.Owning(asked) && !T.WidensWhole(T.Owning(have), T.Owning(asked)) {
		return false
	}
	// The method that the type declares, or the one that an interface type or the constraint
	// of a type parameter lists.
	declared := f.Found.Kind == types.MethodSel && !f.Found.Promoted()
	lister := v
	if f.Found.Promoted() {
		lister = f.Found.Recv
	}
	fi := f.Found.Method.Func
	if !declared {
		fi = f.Found.Asked.Func
		if at := T.IMethodIndex(v, f.Asked.Name, f.Asked.Pkg); f.Found.Kind != types.InterfaceSel && at >= 0 {
			fi = T.IMethod(v, at).Func
		}
	}
	l.told = declared && c.info.Funcs[fi].Waits != 0 || f.Asked.Func >= 0 && c.info.Funcs[f.Asked.Func].Waits != 0
	mine, other := T.Sources(have), T.Sources(asked)
	lends, wanted := len(mine) > 0, len(other) > 0
	either := asked
	if lends {
		either = have
	}
	held, results := c.info.lentValue(either, 0), len(T.DeclaredResults(have))
	function := T.Under(held) == types.KindFunc && T.Lends(either, 0) == 0 && !T.SelfNamed(either)
	related := []diag.Label{}
	decl := c.info.Funcs[fi].Decl
	if decl != 0 {
		n := c.tree.Node(decl)
		text, recv := c.typeName(lister), types.Invalid
		if declared {
			text, recv = c.typeName(f.Found.Recv), f.Found.Recv
		}
		on := receiverName
		if r := c.info.Funcs[fi].Recv; declared && r != 0 && c.info.Objects[r].Name != "" {
			on = c.info.Objects[r].Name
		}
		span := source.Span{Start: c.span(n.A).Start, End: c.span(n.B).End}
		written := T.ListedOn(f.Asked.Name, have, on, recv)
		if n = c.tree.Node(n.B); n.Kind == syntax.NodeSignature && !c.hasClause(n) {
			written = T.Listed(f.Asked.Name, T.Owning(have))
		}
		related = append(related, diag.Label{Span: span, Text: "`" + text + "` " + pick(declared, "has", "lists") + " `" + written + "`"})
	}
	related = append(related, l.related...)
	l.related = related
	// How the interface would list the method that the type has.
	want := f.Asked
	want.Sig = have
	places := false
	for i := range results {
		places = places || T.Lends(have, i) != 0
	}
	if mode := f.Found.Method.Mode; declared && places && mine[0].At < 0 {
		want.Mode, want.Whole = mode, f.Found.Method.Whole
	}
	in := "` in `" + c.typeName(iface) + "`"
	// An interface names the whole of the value that a method is called on, and no field of it.
	whole, part := []string{}, false
	sameWhole := len(other) > 0
	if g := c.info.Funcs[fi]; declared && g.Recv != 0 {
		all := []types.Source{}
		for _, s := range mine {
			src := g.Recv
			if s.At >= 0 {
				src = g.Params[s.At]
			} else if len(s.Path) > 0 {
				part, s.Path = true, []int32{}
			}
			if len(all) > 0 && s.At < 0 && all[len(all)-1].At < 0 {
				continue
			}
			all = append(all, s)
			o := c.info.Objects[src]
			whole = append(whole, pick(s.Self, "&", "")+o.Name+T.PathText(o.Type, s.Path))
		}
		sameWhole = types.EqualSources(all, other)
	}
	at, how := c.apartAt(have, asked)
	lent := "what " + name + " returns borrows from " + c.lendersOf(fi, have, false) + ", which stays lent for as long as the result is used"
	if i := c.eachApart(have, asked); i >= 0 {
		// The clauses stand behind the results, in one of the two or in both.
		nth := "result " + strconv.Itoa(i+1)
		borrows := func(fi int32, sig types.Type) string {
			if own := T.ClauseOf(sig, i); T.Borrows(own) {
				return "borrows from " + c.lendersOf(fi, own, false)
			}
			return "is a value of the caller's own"
		}
		l.reason = "has the method " + name + ", of which " + nth + " " + borrows(fi, have) + ", and the interface lists one of which it " + borrows(f.Asked.Func, asked)
		l.notes = append(l.notes, "a call keeps lent, for as long as a result is used, what the clause of that result names: who calls the method through the interface goes by what the interface lists")
		if part {
			l.help = append(l.help, "an interface names the whole of the value that a method is called on, and no field of it: name the whole in the clauses of the method, and list it with the same ones"+strings.TrimPrefix(in, "`"))
		} else {
			l.help = append(l.help, "when the method is right, list it as `"+c.asked(want)+in)
		}
		return true
	}
	switch {
	case wanted && !lends:
		l.reason = "has the method " + name + " without the `from` clause that the interface lists"
		what := "the caller uses the place where it is, and frees nothing. A method without the clause gives the caller a value of its own"
		if function {
			what = "the function value refers to what is there. A method without the clause returns a function value that borrows from nothing"
		}
		l.notes = append(l.notes, "by the interface, what "+name+" returns borrows from "+c.lendersOf(f.Asked.Func, asked, false)+": "+what)
		names, could, reads := []string{}, declared, false
		for _, s := range other {
			src := int32(0)
			if g := c.info.Funcs[fi]; declared && s.At < 0 {
				src = g.Recv
			} else if declared && s.At < len(g.Params) {
				src = g.Params[s.At]
			}
			o := c.info.Objects[src]
			could = could && src != 0 && o.Name != "" && o.Name != "_" && !c.plainValue(o.Type) && o.Mode != types.ModeSink && !(function && T.IsCopy(o.Type))
			names = append(names, pick(s.Self, "&", "")+o.Name+T.PathText(o.Type, s.Path))
			reads = reads || o.Mode != types.ModeInout
		}
		if could && c.ownFunc(fi) {
			writes := false
			for i := range results {
				writes = writes || T.Lends(asked, i)&types.LendsWrites != 0
			}
			if writes && reads {
				// The clause alone would lend a place that is only read.
				l.help = append(l.help, "to return what the interface lists, declare the receiver of "+name+" `inout`, and end the signature with `from "+inList(names)+"`: the interface lists the method as `inout`, so the caller may write through the result")
			} else {
				l.fixes = append(l.fixes, c.clauseAdded(decl, inList(names), "to return what the interface lists, say so in the signature"))
			}
		}
		if function && !declared && T.OfReceiver(asked) && !T.SelfNamed(asked) {
			// A type that is copied has the method without a clause: see StandsUnborrowed.
			l.notes = append(l.notes, "a type that is copied implements "+name+" without the clause, since what the method returns can refer to nothing in a copy. The type behind `"+c.typeName(lister)+"` may be one that is moved")
			if decl != 0 && c.ownFunc(fi) {
				l.fixes = append(l.fixes, c.clauseAdded(decl, receiverName, "to accept both kinds of types, list the clause here too"))
			}
		}
		l.help = append(l.help, "to give callers "+pick(function, "a function value that owns what it needs", "a value of their own")+" instead, list the method as `"+c.asked(want)+in)
	case lends && !wanted:
		l.reason = "has the method " + name + " with a `from` clause, and the interface lists " + name + " without one"
		l.notes = append(l.notes, lent+": who calls the method through the interface goes by what the interface lists, and would not know of it")
		who := []string{}
		for _, s := range mine {
			at := receiverName
			if g := c.info.Funcs[f.Asked.Func]; s.At >= 0 {
				at = ""
				if s.At < len(g.Params) {
					at = c.info.Objects[g.Params[s.At]].Name
				}
				if at == "" || at == "_" {
					continue
				}
				at = pick(s.Self, "&", "") + at + T.PathText(T.At(have, s.At), s.Path)
			}
			who = append(who, at)
		}
		if spec := c.info.Funcs[f.Asked.Func].Decl; part {
			l.help = append(l.help, "to let the callers know, list the method as `"+c.asked(want)+in+", and write `from "+inList(whole)+"` in the method as well: an interface names the whole of the value that a method is called on, and no field of it")
		} else if len(who) == len(mine) && want.Mode == f.Asked.Mode && c.ownFunc(f.Asked.Func) {
			l.fixes = append(l.fixes, c.clauseAdded(spec, inList(who), "to let the callers know, list the clause in the interface"))
		} else {
			l.help = append(l.help, "to let the callers know, list the method as `"+c.asked(want)+in)
		}
		if declared && !function && results == 1 && T.IsCopy(held) && !T.HoldsBorrow(held) {
			l.help = append(l.help, "to give callers a value of their own, remove the clause of "+name+": "+c.a(held)+" is copied")
		}
	case !T.SameSources(have, asked):
		counted := mine[0].At != other[0].At && c.lendersOf(fi, have, false) == c.lendersOf(f.Asked.Func, asked, false)
		l.reason = "has the method " + name + ", whose result borrows from " + c.lendersOf(fi, have, counted) + ", and the interface lists one whose result borrows from " + c.lendersOf(f.Asked.Func, asked, counted)
		l.notes = append(l.notes, "a call keeps lent what the clause names, for as long as the result is used, and leaves everything else free: who calls the method through the interface would keep the wrong value lent")
		clause := int32(0)
		if decl != 0 {
			clause = c.tree.Node(c.tree.Node(decl).B).E
		}
		switch {
		case part && sameWhole && clause != 0 && c.ownFunc(fi):
			l.fixes = append(l.fixes, diag.Fix{Span: c.span(clause), Replacement: "from " + inList(whole), Text: "an interface names the whole of the value that a method is called on, and no field of it: name that in the method as well"})
		case part:
			l.help = append(l.help, "an interface names the whole of the value that a method is called on, and no field of it: write `from "+inList(whole)+"` in the method, and list it as `"+c.asked(want)+in)
		default:
			l.help = append(l.help, "when the method is right, list it as `"+c.asked(want)+in)
		}
	case how&types.LendsWrites != 0:
		l.reason = "has the method " + name + ", which lends a place to be read, and the caller may write through what the interface lists"
		l.notes = append(l.notes, "a method that an interface lists as `inout`, with a `from` clause that names the receiver, lends a place that can be written through; a method lends such a place only when its own receiver is `inout`")
		if g := c.info.Funcs[fi]; declared && c.ownFunc(fi) && c.tree.Node(decl).D != 0 {
			start := c.span(c.tree.Node(c.tree.Node(decl).D).B).Start
			l.fixes = append(l.fixes, diag.Fix{Span: source.Span{Start: start, End: start}, Replacement: "inout ", Text: "to lend the place for writing, declare the receiver of `" + g.Name + "` `inout`"})
		}
		want.Mode, want.Whole = types.ModeDefault, false
		l.help = append(l.help, "to let callers only read the place, list the method as `"+c.asked(want)+in)
	case how&types.LendsPlace != 0:
		l.reason = "has the method " + name + " with another signature"
		note, help := c.placeApart(have, asked, at, "the method of `"+c.typeName(v)+"`", "the one that is listed")
		l.notes = append(l.notes, note)
		l.help = append(l.help, help)
	default:
		// The place of a whole slice, or a window of it: which of the two is no part of what
		// is written.
		l.reason = "has the method " + name + " with another signature"
		text := "`" + c.typeName(c.info.lentValue(asked, at)) + "`"
		l.notes = append(l.notes,
			"the two signatures are written alike, and they are two: where the result is declared with a type parameter, the method lends the place that holds the whole "+text+", which can be given another value there",
			"a method whose result is declared as "+text+" lends no such place: "+c.lentInstead(c.info.lentValue(asked, at)),
		)
		if T.Lends(asked, at)&types.LendsWhole != 0 {
			l.help = append(l.help, "a method that declares its result with a type parameter of its type lends such a place for every type, as `At` of `type List[T any] struct { items []T }` does with `func (l List[T]) At(i int) T from l`")
		}
	}
	return true
}

// lentInstead says what a function lends whose result is declared with a type itself, where one that declares it with
// a type parameter lends the place.
func (c *checker) lentInstead(t types.Type) string {
	if c.info.Types.Under(t) == types.KindMap {
		return "of a map that is only read it lends the handle, which leads to the entries"
	}
	return "of a slice it lends a window, which may be a part of the slice"
}

// wholeNote says what `inout var` on a method of an interface is for.
const wholeNote = "a method with an `inout var` receiver may grow the slice it is called on, so it needs the variable that owns the slice; a method listed as `inout M()` gets the value as a window, which may be a part of a slice and cannot grow. A method listed as `inout var M()` gets the variable"

// lackChanges puts into words a method whose receiver asks for more than the interface
// grants.
func (c *checker) lackChanges(l lack, v types.Type, iface types.Type, f types.Flaw) lack {
	T := &c.info.Types
	name := f.Asked.Name
	if f.Found.Kind == types.SinkNotPromoted {
		// The method is one of an embedded field, and it takes its receiver over:
		// the type itself has no such method, whatever the interface grants.
		path := c.wayTo(v, f.Found)
		l.reason = "gets `" + name + "` from its embedded field `" + path + "`, where the method has a `sink` receiver, and such a method is not promoted"
		related := []diag.Label{}
		if f.Found.Promoted() {
			l.reason = "gets `" + name + "` from its embedded field `" + path + "`, whose type lists the method as `sink`, and such a method is not promoted"
			related = c.listsPromoted(f.Found, f.Asked)
		} else {
			recv := c.tree.Node(c.tree.Node(c.info.Funcs[f.Found.Method.Func].Decl).D)
			related = append(related, diag.Label{Span: recv.Span, Text: "`" + name + "` takes its receiver by `sink`"})
		}
		related = append(related, l.related...)
		l.related = related
		call := pick(T.Count(T.Results(f.Asked.Sig)) == 0, "", "return ") + "x." + path + "." + name + pick(T.Count(f.Asked.Sig) == 0, "()", "(...)")
		l.notes = append(l.notes, "a method with a `sink` receiver takes ownership of the value it is called on; reached through the outer value it would take a field out of it with nothing to show it, so such a method is not promoted, and `"+c.typeName(v)+"` has no `"+name+"` of its own")
		if why := c.staysOnWay(v, f.Found); len(why) > 0 {
			l.help = append(l.help, why[0])
		} else if T.Kind(v) == types.KindNamed && T.Decl(v) != 0 && c.declaredElsewhere(v) {
			l.notes = append(l.notes, "`"+c.typeName(v)+"` is a type of another package, and its methods are declared there")
		} else if f.Asked.Mode == types.ModeSink && T.Kind(v) == types.KindNamed && T.Decl(v) != 0 {
			l.help = append(l.help, "declare the method on "+c.declaredOn(v)+", which gives the field away by name: `"+c.methodLine(v, f.Asked)+" { "+call+" }`")
		} else if T.Kind(v) == types.KindNamed && T.Decl(v) != 0 {
			want := f.Asked
			want.Mode, want.Whole = types.ModeSink, false
			l.help = append(l.help, "list the method as `"+c.asked(want)+"` in `"+c.typeName(iface)+"`, and declare it on "+c.declaredOn(v)+": `"+c.methodLine(v, want)+" { "+call+" }`")
		}
		return l
	}
	{
		mode := "inout"
		if f.Found.Method.Mode == types.ModeSink {
			mode = "sink"
		}
		if f.Found.Method.Whole {
			mode = "inout var"
		}
		want := f.Asked
		want.Mode, want.Whole = f.Found.Method.Mode, f.Found.Method.Whole
		if f.Found.Promoted() {
			grants := "only lets `" + name + "` read the value"
			note := "an interface grants each method what it may do to the value: a method listed as `inout M()` may change it, and one listed without a mode only reads it. The method of the field may do what the type of the field grants, whatever the field holds"
			if f.Asked.Mode == types.ModeInout {
				grants, note = "lists it as `inout`, which lends a window", wholeNote
			}
			l.reason = "gets the method `" + name + "` from its embedded field `" + c.wayTo(v, f.Found) + "`, whose type lists it as `" + mode + "`, and the interface " + grants
			related := c.listsPromoted(f.Found, f.Asked)
			related = append(related, l.related...)
			l.related = related
			l.notes = append(l.notes, note)
			l.help = append(l.help, "list the method as `"+c.asked(want)+"` in `"+c.typeName(iface)+"`")
			c.ownMethod(&l, v, f.Asked, hidesPromoted)
			return l
		}
		if have := c.methodSig(f.Found); have != types.Invalid && c.onlyClause(have, want.Sig) {
			want.Sig = have
		}
		if f.Found.Method.Whole && f.Found.Method.Mode <= f.Asked.Mode {
			// The interface lists the method as `inout`, and the type's may grow.
			l.reason = "has the method `" + name + "` with an `inout var` receiver, and the interface lists `" + name + "` as `inout`, which lends a window"
			recv := c.tree.Node(c.tree.Node(c.info.Funcs[f.Found.Method.Func].Decl).D)
			related := []diag.Label{{Span: recv.Span, Text: "`" + name + "` takes its receiver by `inout var`: it may grow it"}}
			if T.CalledUnder(f.Found.Recv) {
				// A function type: the method may replace the function value.
				l.reason = "has the method `" + name + "` with an `inout var` receiver, and the interface lists `" + name + "` as `inout`, which lends the function value to be called"
				related = []diag.Label{{Span: recv.Span, Text: "`" + name + "` takes its receiver by `inout var`: it may put another function value in its place"}}
			}
			related = append(related, l.related...)
			l.related = related
			if T.CalledUnder(f.Found.Recv) {
				l.notes = append(l.notes, "a method with an `inout var` receiver may give the variable it is called on another function value; a method listed as `inout M()` is lent the function value to call it, and never replaces it. A method listed as `inout var M()` gets the variable")
				l.help = append(l.help, "to let the method replace the value through the interface, list it as `"+c.asked(want)+"` in `"+c.typeName(iface)+"`")
				l.help = append(l.help, "or declare the receiver of `"+name+"` `inout`, without `var`, when the method only calls the function value")
			} else {
				l.notes = append(l.notes, wholeNote)
				l.help = append(l.help, "to let the method grow the value through the interface, list it as `"+c.asked(want)+"` in `"+c.typeName(iface)+"`")
				l.help = append(l.help, "or declare the receiver of `"+name+"` `inout`, without `var`, when the method leaves the length as it is")
			}
			return l
		}
		l.reason = "has the method `" + name + "` with " + article(mode) + " receiver"
		recv := c.tree.Node(c.tree.Node(c.info.Funcs[f.Found.Method.Func].Decl).D)
		related := []diag.Label{{Span: recv.Span, Text: "`" + name + "` takes its receiver by `" + mode + "`"}}
		related = append(related, l.related...)
		l.related = related
		grants := "only lets `" + name + "` read the value"
		if f.Asked.Mode == types.ModeInout {
			grants = "lets `" + name + "` change the value, and not take it over"
		}
		l.reason += ", and the interface " + grants
		l.notes = append(l.notes, "an interface grants each method what it may do to the value: a method listed as `sink M()` may take it over, one listed as `inout M()` may change it, and one listed without a mode only reads it; a type implements the method when its own receiver asks for no more than the interface grants")
		if mode == "sink" {
			l.help = append(l.help, "to let the method take the value over through the interface, list it as `"+c.asked(want)+"` in `"+c.typeName(iface)+"`: a call then consumes the interface value")
			l.help = append(l.help, "or declare the receiver of `"+name+"` without `sink`, when the method only reads the value")
			return l
		}
		l.help = append(l.help, "to let the method change the value through the interface, list it as `"+c.asked(want)+"` in `"+c.typeName(iface)+"`")
		l.help = append(l.help, "or declare the receiver of `"+name+"` without `inout`, when the method changes nothing")
	}
	return l
}

// hidesPromoted begins the way out of a promoted method that is not what an interface asks for.
const hidesPromoted = "a method that the type declares itself hides the promoted one: declare it on "

// ownMethod offers, for a type of the package that is checked, the declaration of the method that an interface asks for.
func (c *checker) ownMethod(l *lack, v types.Type, asked types.IMethod, how string) {
	T := &c.info.Types
	if T.Kind(v) != types.KindNamed || T.Decl(v) == 0 || c.declaredElsewhere(v) {
		return
	}
	if m, says := c.whereDeclared(v, asked); says {
		l.help = append(l.help, how+c.declaredOn(v)+": `"+c.methodLine(v, m)+" { ... }`")
	}
}

// wayTo names the field that a method comes from which a type has by what it embeds: `Conn`, or `Inner.Conn`.
func (c *checker) wayTo(v types.Type, sel types.Selection) string {
	T := &c.info.Types
	path := []string{}
	for _, step := range sel.Path {
		f := T.Field(T.Underlying(v), int(step))
		path = append(path, f.Name)
		v = f.Type
	}
	return strings.Join(path, ".")
}

// listsPromoted shows where an interface type lists a method that a struct has because it embeds the type. The
// predeclared `error` is declared nowhere, and where the interface that asks for the method is the same one, as
// asked says, that is shown already.
func (c *checker) listsPromoted(sel types.Selection, asked types.IMethod) []diag.Label {
	decl := c.info.Funcs[sel.Asked.Func].Decl
	if decl == 0 || asked.Name != "" && c.info.Funcs[asked.Func].Decl == decl {
		return []diag.Label{}
	}
	return []diag.Label{{Span: c.span(decl), Text: "`" + c.typeName(sel.Recv) + "` lists `" + c.asked(sel.Asked) + "`"}}
}

// doesNotImplement reports a value stored where an interface is expected, of a type
// that does not implement it. v is the type of the value.
func (c *checker) doesNotImplement(x operand, v types.Type, target types.Type, context string, decl int32) {
	f := c.flaw(v, target)
	l := c.lack(v, target, f)
	if l.told {
		return
	}
	d := diag.Diagnostic{
		Code:    l.code,
		Message: "`" + c.typeName(v) + "` does not implement `" + c.typeName(target) + "`: it " + l.reason,
		Primary: diag.Label{Span: c.span(x.node), Text: "this is " + c.describe(x) + ", and " + context + " is " + c.a(target)},
		Related: l.related,
		Notes:   l.notes,
		Help:    l.help,
		Fixes:   l.fixes,
	}
	if c.info.Types.IsUntyped(x.typ) {
		d.Primary.Text = "this constant is stored as " + c.a(v) + ", and " + context + " is " + c.a(target)
	}
	if l.limit != "" {
		d.Message = "storing " + c.a(v) + " in " + c.a(target) + " is not supported yet: " + l.limit
	}
	if T := &c.info.Types; T.IsDynamic(v) && f.Kind == types.MethodMissing {
		// The value it holds may still be of a type that has the method.
		d.Help = append(d.Help, "to ask whether the value it holds is "+c.a(target)+", write a type assertion: `"+c.enclose(x.node)+".("+c.typeName(target)+")` yields `"+c.typeName(T.Optional(target))+"`")
	}
	if _, of, ok := c.cursorOf(v); ok && c.way(typed(of), target).state == wayFound {
		text := "*" + c.enclose(x.node)
		d.Notes = []string{"a cursor has the methods of the value that it is at, and is no such value itself"}
		d.Help = []string{"use the value, `" + text + "`" + pick(c.info.Types.IsCopy(of), "", ", which a parameter is lent where it is"+pick(c.info.Types.Cloneable(of), "; one that is kept is a copy, `clone("+text+")`", ""))}
	}
	if decl != 0 {
		d.Related = append(d.Related, diag.Label{Span: c.span(decl), Text: context + " is declared here"})
	}
	if told := (diag.Diagnostic{}); c.stillToCome(&told, x.node, v, func(elem types.Type) bool { return c.fits(elem, target) }) {
		d.Notes, d.Help, d.Fixes = told.Notes, told.Help, []diag.Fix{}
	}
	c.report(d)
}

// stores notes that a value of type v is stored in an interface somewhere in the
// program: from then on its methods may be called through an interface.
func (c *checker) stores(v types.Type) {
	T := &c.info.Types
	if v == types.Invalid || T.IsUntyped(v) {
		return
	}
	if T.Mentions(v) {
		// A value of a type parameter, or of a type made of one: which type is
		// stored is known for each instance of the function being checked.
		if c.depends != 0 {
			c.paramStored = append(c.paramStored, typeUse{from: c.depends, typ: v})
		}
		c.needsMethods(v)
		return
	}
	if T.IsUnion(v) {
		for i := 0; i < T.NumMembers(v); i++ {
			c.stores(T.Member(v, i))
		}
		return
	}
	if T.IsInterface(v) || c.stored[v] {
		return
	}
	c.stored[v] = true
	c.storedList = append(c.storedList, v)
	c.wantMethods(v, map[types.Type]bool{})
}

// looksFor notes that the program asks whether a value of the interface type holder holds a v, or a
// member of the union v. The question names the table with the methods of a v that the interface lists,
// so those are made. The value is not stored by that: no call through an interface finds a method of it.
// The bodies of all its methods are read, since the program keeps every method of a type that it looks
// for (see mir.Reached).
func (c *checker) looksFor(holder types.Type, v types.Type) {
	T := &c.info.Types
	switch {
	case v == types.Invalid || holder == types.Invalid:
	case T.Mentions(v) || T.Mentions(holder):
		if c.depends != 0 {
			c.paramAsks = append(c.paramAsks, memberAsk{from: c.depends, holder: holder, asked: v})
		}
		c.needsMethods(v)
	case T.IsUnion(v):
		for i := 0; i < T.NumMembers(v); i++ {
			c.looksFor(holder, T.Member(v, i))
		}
	case !T.IsInterface(v) && !c.stored[v]:
		c.needsMethods(v)
		c.promotesIn(v)
		for i := 0; i < T.NumIMethods(holder); i++ {
			if sel := T.MethodOf(v, T.IMethod(holder, i).Name, T.IMethod(holder, i).Pkg); sel.Kind == types.MethodSel {
				c.needs(sel.Method.Func)
				c.want(sel)
			}
		}
	}
}

// throughInterfaces gives every call through an interface the functions it may reach:
// the method of each type that implements the interface and is stored in an interface
// somewhere in the program. No other method can be what such a call finds. The order
// in which package variables are initialized depends on it: whatever a method reads
// must have its value before a call that may reach the method runs.
func (c *checker) throughInterfaces() {
	T := &c.info.Types
	asked := map[dynamicCall]bool{}
	for next := 0; next < len(c.dynamicCalls); next++ {
		call := c.dynamicCalls[next]
		for _, v := range c.storedList {
			if c.flaw(v, call.iface).Kind != types.NoFlaw {
				continue
			}
			sel := T.MethodOf(v, call.name, call.pkg)
			if sel.Promoted() {
				// The call goes on to what the field holds.
				c.leadsOnTo(call, sel.Recv, asked)
			} else if sel.Kind == types.MethodSel {
				c.mayReach(call, sel.Method.Func)
			}
		}
	}
	c.dynamicCalls = []dynamicCall{}
}

// mayReach notes that a call through an interface may reach a function.
func (c *checker) mayReach(call dynamicCall, fi int32) {
	obj := c.info.Funcs[fi].Object
	for _, have := range c.uses[call.from] {
		if have == obj {
			return
		}
	}
	list := c.uses[call.from]
	list = append(list, obj)
	c.uses[call.from] = list
	if call.bound {
		c.boundUse[edge{from: call.from, to: obj}] = true
	} else {
		c.indirectUse[edge{from: call.from, to: obj}] = true
	}
}

// leadsOnTo notes that a call through an interface reaches a struct that has the method from another interface
// type, which it embeds: the call reaches what one on a value of that type does.
func (c *checker) leadsOnTo(call dynamicCall, iface types.Type, asked map[dynamicCall]bool) {
	T := &c.info.Types
	call.iface = iface
	if asked[call] {
		return
	}
	asked[call] = true
	if T.IsDynamic(iface) {
		c.dynamicCalls = append(c.dynamicCalls, call)
		return
	}
	for i := 0; i < T.NumMembers(iface); i++ {
		if own := T.LookupFrom(T.Member(iface, i), call.name, call.pkg); own.Promoted() {
			c.leadsOnTo(call, own.Recv, asked)
		} else if own.Kind == types.MethodSel {
			c.mayReach(call, own.Method.Func)
		}
	}
}

// isA reports whether a value of the type m is found where a type assertion or a case
// of a type switch asks for t: t is m itself, a union that lists m, or an interface
// that m implements.
func (c *checker) isA(m types.Type, t types.Type) bool {
	T := &c.info.Types
	switch {
	case m == t:
		return true
	case T.IsUnion(t):
		return T.MemberIndex(t, m) >= 0
	case T.IsDynamic(t):
		return c.flaw(m, t).Kind == types.NoFlaw
	}
	return false
}

// foundAs reports whether a value of a union is found where t is asked for. Where t is an interface
// type, what is found is a value of it that holds the member, whose methods may be called through it.
func (c *checker) foundAs(union types.Type, t types.Type) bool {
	T := &c.info.Types
	found := false
	for i := 0; i < T.NumMembers(union); i++ {
		m := T.Member(union, i)
		if !c.isA(m, t) {
			continue
		}
		found = true
		if T.IsDynamic(t) {
			c.stores(m)
		}
	}
	return found
}

// onlyFor says for which types a type that is no interface has the methods of iface, as in "only where
// `T` is `int`", where the answer hangs on what the type parameters of the function being checked stand
// for. It says nothing where the answer is the same for every type.
func (c *checker) onlyFor(v types.Type, iface types.Type) string {
	T := &c.info.Types
	if c.flaw(v, iface).Kind != types.MethodDiffers {
		return ""
	}
	asked, have := []types.Type{}, []types.Type{}
	for i := 0; i < T.NumIMethods(iface); i++ {
		f := T.Lacks(v, T.IMethod(iface, i))
		if f.Kind == types.NoFlaw {
			continue
		}
		if f.Kind != types.MethodDiffers {
			return ""
		}
		asked = append(asked, f.Asked.Sig)
		have = append(have, f.Have)
	}
	return c.sameWhere(asked, have)
}

// lasting is flaw for a type that implements iface for no type arguments. A method that differs for
// some of them only is passed over for one that the type lacks for all.
func (c *checker) lasting(v types.Type, iface types.Type) types.Flaw {
	T := &c.info.Types
	first := c.flaw(v, iface)
	if first.Kind != types.MethodDiffers || T.IsInterface(v) {
		return first
	}
	for i := 0; i < T.NumIMethods(iface); i++ {
		f := T.Lacks(v, T.IMethod(iface, i))
		if f.Kind != types.NoFlaw && (f.Kind != types.MethodDiffers || c.sameWhere([]types.Type{f.Asked.Sig}, []types.Type{f.Have}) == "") {
			return f
		}
	}
	return first
}

// sameWhere says for which types that the type parameters of the function being checked may stand for
// the types of two lists are the same, one by one: see onlyFor.
func (c *checker) sameWhere(some []types.Type, others []types.Type) string {
	T := &c.info.Types
	if c.depends == 0 || c.info.Objects[c.depends].Kind != ObjFunc {
		return ""
	}
	params := c.info.Funcs[c.info.Objects[c.depends].Func].TParams
	bound, fixed := nothingSaid(len(params))
	open := false // both name a type parameter, and no one type can be told
	for i, x := range some {
		y := others[i]
		if x == y {
			continue
		}
		if !T.Mentions(x) {
			x, y = y, x
		}
		if T.Mentions(y) {
			open = true
			said, set := nothingSaid(len(params))
			back, reset := nothingSaid(len(params))
			if !T.Unify(x, y, params, said, set, true) && !T.Unify(y, x, params, back, reset, true) {
				return ""
			}
			continue
		}
		if !T.Mentions(x) || !T.Unify(x, y, params, bound, fixed, true) {
			return ""
		}
	}
	names := []string{}
	for i, t := range bound {
		if t == types.Invalid {
			continue
		}
		if constraint := T.ParamConstraint(params[i]); constraint != types.Invalid && !T.Mentions(constraint) && T.Satisfies(t, constraint).Kind != types.Met {
			return "" // the type parameter never stands for this type
		}
		names = append(names, "`"+c.typeName(params[i])+"` is `"+c.typeName(t)+"`")
	}
	if open || len(names) == 0 {
		return forSome
	}
	return "only where " + list(names)
}

// sameForSome reports whether two signatures are the same for some types that the type parameters of
// the function being checked may stand for. Where both name one, nothing more is asked.
func (c *checker) sameForSome(a types.Type, b types.Type) bool {
	T := &c.info.Types
	return T.SameButWhole(a, b) || T.Mentions(a) && T.Mentions(b) || c.sameWhere([]types.Type{a}, []types.Type{b}) != ""
}

// memberOnlyFor is onlyFor for the members of a union, and for a type that one of them may be, or a
// union that may list one of them. A type parameter by itself is no such type: nothing says that it
// stands for a member.
func (c *checker) memberOnlyFor(union types.Type, t types.Type) string {
	T := &c.info.Types
	asked := []types.Type{t}
	if T.IsUnion(t) {
		asked = []types.Type{}
		for i := 0; i < T.NumMembers(t); i++ {
			asked = append(asked, T.Member(t, i))
		}
	}
	first := ""
	for i := 0; i < T.NumMembers(union); i++ {
		m := T.Member(union, i)
		for _, a := range asked {
			if T.IsDynamic(a) {
				first = either(first, c.onlyFor(m, a))
			} else if !T.IsParam(a) && !T.IsParam(m) {
				first = either(first, c.sameWhere([]types.Type{m}, []types.Type{a}))
			}
		}
	}
	return first
}

const forSome = "only for some type arguments"

// either joins what onlyFor says of two types of which one is enough.
func either(one string, other string) string {
	if one == "" || one == other {
		return other
	}
	if other == "" {
		return one
	}
	return forSome
}

const checkedOnce = "a function is checked once, for all the types that its type parameters may stand for: a question that can succeed for some of them only would leave the code that follows it unchecked"

// askedOfAny offers another way to ask the value of the type xt for a t, where the type of the one or
// the other says too little: an `any` holds a value of every type.
func (c *checker) askedOfAny(xt types.Type, t types.Type, value int32) []string {
	T := &c.info.Types
	for _, x := range []types.Type{xt, t} {
		if c.flaw(x, c.info.Any).Kind != types.NoFlaw || T.HoldsBorrow(x) || T.OfOneGoroutine(x) {
			return []string{}
		}
	}
	return []string{"ask a value of the type `any`, which may hold every type: give `" + c.text(value) + "` to a function with a parameter `v any`, and write `v.(" + c.typeName(t) + ")` there"}
}

// answeredForSome reports a question that can succeed for some type arguments only: says is what is
// asked, only for which types it is so, and where says what can never happen for the others.
func (c *checker) answeredForSome(d diag.Diagnostic, says string, only string, xt types.Type, t types.Type, value int32, where string) {
	d.Message = says + " " + only
	d.Primary.Text = "for any other type argument, " + where
	d.Notes = append(d.Notes, checkedOnce)
	d.Help = c.askedOfAny(xt, t, value)
	c.report(d)
}

// canHold checks that a value of the interface type xt may hold what a type assertion
// or a case of a type switch asks for, and reports a question that has only one answer.
// In a function with type parameters that is so for a question that can succeed for some
// types only: the code that follows it would be checked in no form of the function.
// at is the type that is asked for, value the expression that is asked, and where says
// what can never happen.
func (c *checker) canHold(xt types.Type, t types.Type, at int32, value int32, where string) bool {
	T := &c.info.Types
	c.complete(t)
	d := diag.Diagnostic{
		Code:    diag.ImpossibleAssertion,
		Primary: diag.Label{Span: c.span(at), Text: where},
		Related: []diag.Label{{Span: c.span(value), Text: "this is " + c.a(xt)}},
	}
	if T.HoldsBorrow(t) {
		d.Message = "`" + c.text(value) + "` never holds " + c.a(t) + ", which is a view"
		if view := c.viewIn(t); view != t {
			d.Message = "`" + c.text(value) + "` never holds " + c.a(t) + ", which may hold a view"
		}
		d.Notes = []string{"an interface value can be kept anywhere, and for any time, and a view must not outlive what it borrows from: so none is ever stored in one"}
		c.report(d)
		return false
	}
	if T.IsDynamic(xt) && c.neverStored(t) {
		d.Message = "`" + c.text(value) + "` never holds " + c.a(t) + ", which one goroutine at a time may reach"
		_, declared := c.ofOne(t)
		d.Related = append(d.Related, declared...)
		d.Notes = []string{"the type of an interface value does not say what it holds, so the value may be shared, and then several goroutines reach it at once: so none of such a type is ever stored in one"}
		c.report(d)
		return false
	}
	if T.IsUnion(xt) {
		found := c.foundAs(xt, t)
		if T.IsDynamic(t) && c.depends != 0 && (T.Mentions(xt) || T.Mentions(t)) {
			c.paramAsks = append(c.paramAsks, memberAsk{from: c.depends, holder: xt, asked: t})
			c.needsMethods(xt) // a member that fits for some type arguments alone is found with them
		}
		if found {
			return !c.seenAsMethods(xt, t, at, value)
		}
		if only := c.memberOnlyFor(xt, t); only != "" {
			c.answeredForSome(d, "a member of `"+c.typeName(xt)+"` "+pick(T.IsDynamic(t), "implements `"+c.typeName(t)+"`", "is "+c.a(t)), only, xt, t, value, where)
			return false
		}
		if !T.IsInterface(t) {
			c.notAMember(at, t, xt, value, where)
			return false
		}
		d.Message = "no member of `" + c.typeName(xt) + "` is " + c.a(t)
		d.Notes = []string{c.a(xt) + " holds exactly one of: " + c.members(xt)}
		if T.IsUnion(t) {
			d.Notes = append(d.Notes, c.a(t)+" holds exactly one of: "+c.members(t))
		} else {
			d.Message = "no member of `" + c.typeName(xt) + "` implements `" + c.typeName(t) + "`"
			first := T.Member(xt, 0)
			d.Notes = append(d.Notes, "for one, `"+c.typeName(first)+"` "+c.lack(first, t, c.lasting(first, t)).reason)
		}
		c.report(d)
		return false
	}
	c.looksFor(xt, t)
	switch {
	case T.IsUnion(t):
		for i := 0; i < T.NumMembers(t); i++ {
			if c.flaw(T.Member(t, i), xt).Kind == types.NoFlaw {
				return true
			}
		}
		only := ""
		for i := 0; i < T.NumMembers(t); i++ {
			only = either(only, c.onlyFor(T.Member(t, i), xt))
		}
		if only != "" {
			c.answeredForSome(d, "a member of `"+c.typeName(t)+"` implements `"+c.typeName(xt)+"`", only, xt, t, value, where)
			return false
		}
		first := T.Member(t, 0)
		d.Message = "no member of `" + c.typeName(t) + "` implements `" + c.typeName(xt) + "`"
		d.Notes = []string{
			c.a(xt) + " holds a value of a type that implements it, and " + c.a(t) + " holds exactly one of: " + c.members(t),
			"for one, `" + c.typeName(first) + "` " + c.lack(first, xt, c.lasting(first, xt)).reason,
		}
		c.report(d)
		return false
	case T.IsDynamic(t):
		for i := 0; i < T.NumIMethods(t); i++ {
			m := T.IMethod(t, i)
			k := T.IMethodIndex(xt, m.Name, m.Pkg)
			if k < 0 || c.sameForSome(T.IMethod(xt, k).Sig, m.Sig) {
				// One method stands for both where the two differ only in which
				// parameters are the caller's variable: one that takes `inout`. Where a
				// type parameter stands in one of them, they may be the same for some type.
				continue
			}
			d.Message = "no type implements both `" + c.typeName(xt) + "` and `" + c.typeName(t) + "`"
			d.Notes = []string{"`" + c.typeName(xt) + "` asks for `" + c.asked(T.IMethod(xt, k)) + "`, and `" + c.typeName(t) + "` for `" + c.asked(m) + "`; a type has one method of each name"}
			c.report(d)
			return false
		}
		return true
	}
	f := c.lasting(t, xt)
	if f.Kind == types.NoFlaw {
		return true
	}
	if only := c.onlyFor(t, xt); only != "" {
		c.answeredForSome(d, "`"+c.text(value)+"` holds "+c.a(t), only, xt, t, value, where)
		return false
	}
	l := c.lack(t, xt, f)
	if l.told {
		return false
	}
	d.Message = "`" + c.text(value) + "` never holds " + c.a(t) + ": `" + c.typeName(t) + "` does not implement `" + c.typeName(xt) + "`"
	d.Primary.Text = "`" + c.typeName(t) + "` " + l.reason
	if l.reason == "" {
		d.Primary.Text = l.limit
	}
	d.Related = append(d.Related, l.related...)
	notes := []string{c.a(xt) + " holds a value of a type that implements it; " + strings.ToLower(where[:1]) + where[1:] + " because no such value is " + c.a(t)}
	notes = append(notes, l.notes...)
	d.Notes = notes
	d.Help, d.Fixes = l.help, l.fixes
	if p := T.Elem(t); T.IsParam(t) || T.IsShared(t) && T.IsParam(p) {
		// The type arguments decide, and here nothing is known of them.
		d.Message = "nothing says that `" + c.typeName(t) + "` implements `" + c.typeName(xt) + "`, so `" + c.text(value) + "` cannot be asked for " + c.a(t)
		d.Notes[0] = c.a(xt) + " holds a value of a type that implements it"
		switch {
		case f.Kind == types.HoldsError:
			d.Help = []string{"if no result type has to be asked for, give `" + c.typeName(t) + "` the constraint `any`: it then stands for none"}
		case T.IsShared(t):
			d.Help = c.askedOfAny(xt, t, value)
		}
	}
	c.report(d)
	return false
}

// notAMember reports a type that a union can never hold.
func (c *checker) notAMember(at int32, t types.Type, union types.Type, value int32, where string) {
	d := diag.Diagnostic{
		Code:    diag.NotAMember,
		Message: "`" + c.typeName(t) + "` is not a member of `" + c.typeName(union) + "`",
		Primary: diag.Label{Span: c.span(at), Text: where},
		Related: []diag.Label{{Span: c.span(value), Text: "this is " + c.a(union)}},
		Notes:   []string{c.a(union) + " holds exactly one of: " + c.members(union)},
	}
	if c.info.Types.IsParam(t) {
		d.Message = "`" + c.text(value) + "` cannot be asked for " + c.a(t) + ", which is a type parameter"
		d.Primary.Text = "nothing says which member of `" + c.typeName(union) + "` this is"
		d.Notes = append(d.Notes, checkedOnce)
		d.Help = c.askedOfAny(union, t, value)
	}
	c.report(d)
}

// notAUnion reports a type assertion or a type switch on a value whose type is known
// when the program is compiled.
func (c *checker) notAUnion(x operand, at source.Span, what string) {
	d := diag.Diagnostic{
		Code:    diag.NotAUnion,
		Message: "`" + c.text(x.node) + "` is " + c.describe(x) + ", so there is no type to ask for",
		Primary: diag.Label{Span: at, Text: what + " asks which type a union or an interface value holds"},
		Related: []diag.Label{{Span: c.span(x.node), Text: "the type of this is known when the program is compiled"}},
	}
	if c.wraps(x.typ) {
		d.Help = []string{"to find out whether a value is there, write `" + c.text(x.node) + " or { ... }` or `if v := " + c.text(x.node) + " { ... }`"}
	}
	if T := &c.info.Types; T.IsParam(x.typ) {
		p := c.typeName(x.typ)
		d.Related = []diag.Label{{Span: c.span(x.node), Text: "a value of the type parameter `" + p + "`"}}
		d.Notes = []string{"`" + p + "` stands for one type in each use of the function, which is known when that use is compiled: there is nothing to ask when the program runs, and the function is checked once, for every such type"}
		d.Help = []string{"a function that does different things for different types takes an interface or a union, as in `" + c.text(x.node) + " any`, and asks that"}
		if label, ok := c.declaredParam(x.typ); ok {
			d.Related = append(d.Related, label)
		}
	}
	c.starWanted(&d, x.node, x.typ, true, func(elem types.Type) bool { return c.info.Types.Under(elem) == types.KindInterface })
	c.report(d)
}

// typeAssert checks `x.(T)`, which yields a `T?`: the value when x holds a `T`.
func (c *checker) typeAssert(node int32) operand {
	T := &c.info.Types
	n := c.tree.Node(node)
	if n.B == 0 {
		c.expr(n.A)
		c.report(diag.Diagnostic{
			Code:    diag.MisplacedTypeGuard,
			Message: "`" + c.text(node) + "` can only be the header of a type switch",
			Primary: diag.Label{Span: source.Span{Start: c.span(n.A).End, End: n.Span.End}, Text: "`.(type)` is not an expression with a value"},
			Help:    []string{"write `switch v := " + c.text(n.A) + ".(type) { case ...: }`, or ask for one type with a type assertion, as in `" + c.text(n.A) + ".(T)`"},
		})
		return invalid()
	}
	// Under `&` the assertion borrows what it finds, where it is.
	amp, direct, asked, holds := c.ampFor == node, c.unwrapOf == node, c.askedOf == node, c.ampHolds == node
	part, used := c.partRead == node && !amp, c.partUse
	c.ampFor, c.unwrapOf, c.askedOf, c.ampHolds = 0, 0, 0, 0
	x := c.readPart(n.A)
	c.single(&x)
	c.defaultType(&x)
	t := c.typ(n.B)
	if x.mode == modeInvalid || t == types.Invalid {
		return invalid()
	}
	c.complete(x.typ)
	if T.Under(x.typ) != types.KindInterface {
		c.notAUnion(x, source.Span{Start: c.span(n.A).End, End: n.Span.End}, "a type assertion")
		return invalid()
	}
	if !c.canHold(x.typ, t, n.B, n.A, "this type assertion can never succeed") {
		return invalid()
	}
	if at := T.MemberIndex(x.typ, t); at >= 0 {
		c.info.Aux[node] = int32(at)
	}
	if x.lent != 0 {
		x.root = x.lent
	}
	place := x.mode == modeVar || x.place
	if holds && !place {
		amp = false // what is found is taken out of a value that no variable holds
	}
	found := operand{mode: modeValue, typ: c.optional(t, node)}
	if part && place && !T.IsCopy(t) && c.leftWhole(x, t, used) && !(T.Under(t) == types.KindParam && T.MayBeInterface(t)) && !(T.IsUnion(t) && T.MemberIndex(x.typ, t) < 0) {
		// Only a part of what it finds is read: it stays where it is (see readPart).
		amp = true
		c.info.InPlace[node], c.lookedInto[node] = true, true
		c.mayGiveLater(node, x)
	}
	switch {
	case amp && !place:
		if !x.dropped {
			c.notAPlace(n.A)
		}
		found.dropped = true
	case amp && c.askedToGrow(n.A, t, n.B):
		return invalid()
	case amp:
		found.root, found.place, found.amp = x.root, true, true
		if T.Under(t) == types.KindParam && T.MayBeInterface(t) {
			c.seenAsParam(n.B, n.A, t, "where `"+c.text(n.A)+"` can be given away, take the value out, without the `&`: `"+c.text(n.A)+".("+c.typeName(t)+")` is a `"+c.typeName(t)+"` of its own")
			return invalid()
		}
		if T.IsUnion(t) && T.MemberIndex(x.typ, t) < 0 {
			// What is found is seen as a union it is no member of: a borrow of it
			// would be a value that is built, which is no place. As a set of methods
			// it is an interface value that is lent (seenFrom).
			c.seenAsUnion(n.B, n.A, x.typ, t, "`&"+c.text(n.A)+".(", ")`", "or take the value out, without the `&`: `"+c.text(n.A)+".("+c.typeName(t)+")` is a `"+c.typeName(t)+"` of its own")
		}
	case asked:
		// Compared with `none`: nothing is taken out.
	case place && !T.IsCopy(t):
		// The value moves out of the place the assertion is made on.
		how := "taken out by a type assertion"
		if direct {
			how = unwrapping
		}
		c.asserted = t
		gives := c.consume(&x, how)
		c.asserted = types.Invalid
		if !gives {
			return invalid()
		}
	case place && (x.root != 0 || c.rootOf(n.A) != 0 || c.behindRaw(n.A) != 0):
		c.copiedPlace[node] = true
	}
	return found
}

// SwitchTakes is what Aux holds for the guard of a type switch, the `x.(type)`, when a
// case takes what x holds out of it: x is used up by the switch. Without it the switch
// only reads x.
const SwitchTakes = 1

// seenAsUnion reports a form that borrows what a value holds and names for it a union
// the value is no member of: the borrow would be a value that is built, which is no
// place. This is a rule of the language, not a limit of this version. A form that
// names a set of methods is compiled: the borrow is an interface value that is lent.
// node is the name of the union, held the value that is looked into and stored its
// type. before and after are what a borrow of one member is written with around the
// name of the member, and taken is the help that says how to take the value out.
func (c *checker) seenAsUnion(node int32, held int32, stored types.Type, u types.Type, before string, after string, taken string) {
	T := &c.info.Types
	members := []string{}
	for i := 0; i < T.NumMembers(u) && i < 3; i++ {
		members = append(members, before+c.typeName(T.Member(u, i))+after)
	}
	list := strings.Join(members, ", ")
	if T.NumMembers(u) > 3 {
		list += " and so on"
	}
	name := c.typeName(u)
	c.report(diag.Diagnostic{
		Code:    diag.NotBorrowable,
		Message: "what `" + c.text(held) + "` holds cannot be borrowed as the union `" + name + "`",
		Primary: diag.Label{Span: c.span(node), Text: "a `" + name + "` would have to be built around the value, and what is built is no place"},
		Related: []diag.Label{{Span: c.span(held), Text: "`" + c.text(held) + "` is " + c.a(stored) + ", which holds each value as the type it was stored with"}},
		Notes:   []string{"a borrow of what a value holds names a type the value is stored as, or an interface type that is a set of methods"},
		Help: []string{
			"borrow it as each type that `" + name + "` lists, in turn: " + list,
			taken,
		},
	})
}

// seenAsParam reports a borrow of what an interface value holds as a type parameter
// that may stand for an interface type. A borrow names a type the value is stored as:
// for an interface type that is a set of methods the borrow would be an interface value
// that is lent, which is never given another value, and for a closed union there would
// be nothing to borrow. A body is right for every type its type parameters admit, so
// the form is refused where it is written. node names the type parameter and held is
// the value that is asked.
func (c *checker) seenAsParam(node int32, held int32, param types.Type, taken string) {
	name := c.typeName(param)
	d := diag.Diagnostic{
		Code:    diag.NotBorrowable,
		Message: "what `" + c.text(held) + "` holds cannot be borrowed as `" + name + "`, which may stand for an interface type",
		Primary: diag.Label{Span: c.span(node), Text: "for an interface type this would be no place that holds a `" + name + "`"},
		Notes: []string{
			"a borrow of what a value holds names a type the value is stored as. No value is stored as an interface type: with `" + name + "` standing for a set of methods the borrow would only lend what is held, and could not be given another value, and with a closed union there would be nothing to borrow",
			"the body of a function with type parameters is checked once, for every type its type parameters admit",
		},
		Help: []string{},
	}
	// The value is taken out only of what can be given away: a variable of the
	// function's own or a `sink` parameter.
	if inner := c.bare(held); c.tree.Node(inner).Kind == syntax.NodeIdent {
		if o := c.info.Objects[c.info.Ref[inner]]; o.Kind == ObjVar && !o.Borrow && !o.Window && !o.Seen && (!o.Param || o.Mode == types.ModeSink) {
			d.Help = append(d.Help, taken)
		}
	}
	if label, ok := c.declaredParam(param); ok {
		d.Related = append(d.Related, label)
	}
	if constraint := c.info.Types.ParamConstraint(param); constraint == types.Invalid || c.info.Types.NumTerms(constraint) == 0 {
		d.Help = append(d.Help, "list the types `"+name+"` may stand for in its constraint, as in `["+name+" ~int | ~string]`: none of them is an interface type then, and the borrow is a place")
	}
	c.report(d)
}

// typeSwitch checks a type switch.
func (c *checker) typeSwitch(node int32, label string) {
	T := &c.info.Types
	n := c.tree.Node(node)
	c.open()
	if n.A != 0 {
		c.header(n.A)
	}
	guard, bind := n.B, int32(0)
	if g := c.tree.Node(guard); g.Kind == syntax.NodeAssign {
		bind, guard = c.tree.ListAt(g.A, 0), c.tree.ListAt(g.B, 0)
	}
	if bind != 0 && (c.tree.Node(bind).Kind != syntax.NodeIdent || c.tree.Name(bind) == "_") {
		if c.tree.Node(bind).Kind != syntax.NodeIdent {
			c.report(diag.Diagnostic{
				Code:    diag.NoNewVariables,
				Message: "`:=` declares variables, and `" + c.text(bind) + "` is not a name",
				Primary: diag.Label{Span: c.span(bind), Text: "only a name can stand on the left of `:=`"},
			})
		}
		bind = 0
	}
	// With `&x.(type)` the variable of each case borrows what the value holds.
	amp, from := false, guard
	if g := c.tree.Node(guard); g.Kind == syntax.NodeUnary && g.Op == syntax.And {
		amp, guard = true, g.A
	}
	value := c.tree.Node(guard).A
	if amp {
		c.unwrapsTo(value)
	}
	x := c.readPart(value)
	c.single(&x)
	c.defaultType(&x)
	if x.lent != 0 {
		x.root = x.lent
	}
	place := x.mode == modeVar || x.place
	if amp && x.mode != modeInvalid && !place {
		if !x.dropped {
			c.notAPlace(value)
		}
		amp = false
	}
	taken, refused := false, false
	if x.mode != modeInvalid {
		c.complete(x.typ)
		if T.Under(x.typ) != types.KindInterface {
			c.notAUnion(x, source.Span{Start: c.span(value).End, End: c.span(guard).End}, "a type switch")
			refused = true
			x.mode = modeInvalid
		}
	}
	union := x.mode != modeInvalid && T.IsUnion(x.typ)
	covered := []bool{}
	if union {
		covered = make([]bool, T.NumMembers(x.typ))
	}
	c.targets = append(c.targets, target{node: node, label: label, fn: c.fn})
	seen := map[types.Type]int32{}
	defaultAt := int32(0)
	used, open := false, false
	cases := c.tree.ListLen(n.C)
	for i := 0; i < cases; i++ {
		clause := c.tree.ListAt(n.C, i)
		cn := c.tree.Node(clause)
		if cn.Flag&syntax.FlagDefault != 0 {
			if defaultAt != 0 {
				c.report(diag.Diagnostic{
					Code:    diag.DuplicateCase,
					Message: "this `switch` has two `default` clauses",
					Primary: diag.Label{Span: source.Span{Start: cn.Span.Start, End: cn.Span.Start + len("default")}, Text: "a second `default`"},
					Related: []diag.Label{{Span: source.Span{Start: c.span(defaultAt).Start, End: c.span(defaultAt).Start + len("default")}, Text: "the first is here"}},
				})
			} else {
				defaultAt = clause
			}
		}
		// The variable of the switch has the type of the case when the case names one
		// type, and the type of the value otherwise.
		narrowed, count := types.Invalid, c.tree.ListLen(cn.A)
		for k := 0; k < count; k++ {
			v := c.tree.ListAt(cn.A, k)
			t := c.typ(v)
			if t == types.Invalid {
				continue
			}
			if first, twice := seen[t]; twice {
				c.report(diag.Diagnostic{
					Code:    diag.DuplicateCase,
					Message: "the type `" + c.typeName(t) + "` appears in two cases of this `switch`",
					Primary: diag.Label{Span: c.span(v), Text: "this case can never be chosen"},
					Related: []diag.Label{{Span: c.span(first), Text: "the first case with this type"}},
					Notes:   []string{"the cases are tried in order, and the first that matches is taken"},
				})
				continue
			}
			seen[t] = v
			if union {
				// A case covers every member that is of its type: an interface may
				// cover several.
				for m := range covered {
					if c.isA(T.Member(x.typ, m), t) {
						covered[m] = true
					}
				}
				if at := T.MemberIndex(x.typ, t); at >= 0 {
					c.info.Aux[v] = int32(at)
				}
			}
			if x.mode == modeInvalid || !c.canHold(x.typ, t, v, value, "this case can never be chosen") {
				continue
			}
			if amp && c.askedToGrow(value, t, v) {
				continue
			}
			if count == 1 {
				narrowed = t
			}
		}
		c.open()
		obj := int32(0)
		if bind != 0 {
			t := narrowed
			if x.mode != modeInvalid && (count != 1 || cn.Flag&syntax.FlagDefault != 0) {
				t = x.typ
			}
			o := Object{Kind: ObjVar, Name: c.tree.Name(bind), Type: t, Ident: bind, Func: c.fn, state: resolved}
			if amp && x.mode != modeInvalid {
				// A borrow of a slice is a window that can be written through.
				o.Borrow, o.Window = T.Under(t) != types.KindSlice, T.Under(t) == types.KindSlice
				o.ReadOnly, o.Source, o.From = c.sealed(x.root, from), x.root, from
				if count == 1 && cn.Flag&syntax.FlagDefault == 0 {
					// The variable is what the case found, seen as the type the case
					// names. As a set of methods it is an interface value that is lent,
					// which can be read. As a union it would have to be built.
					o.Seen = T.IsDynamic(t)
					if T.Under(t) == types.KindParam && T.MayBeInterface(t) {
						c.seenAsParam(c.tree.ListAt(cn.A, 0), value, t, "switch on the value without the `&`: the variable of this case is then a `"+c.typeName(t)+"` of its own")
					}
					if T.IsUnion(t) && T.MemberIndex(x.typ, t) < 0 {
						c.seenAsUnion(c.tree.ListAt(cn.A, 0), value, x.typ, t, "`case ", ":`", "or switch on the value without the `&`: the variable of this case is then a `"+c.typeName(t)+"` of its own")
					}
				}
			}
			obj = c.add(o)
			c.declare(obj)
			c.info.Implicit[clause] = obj
		}
		body := c.tree.ListLen(cn.B)
		for k := 0; k < body; k++ {
			s := c.tree.ListAt(cn.B, k)
			if k == body-1 && c.tree.Node(s).Kind == syntax.NodeFallthrough {
				c.report(diag.Diagnostic{
					Code:    diag.MisplacedBranch,
					Message: "`fallthrough` cannot be used in a type switch",
					Primary: diag.Label{Span: c.span(s), Text: "the next case is for a value of another type"},
					Notes:   []string{"in each case of a type switch the value has the type that the case names, so the statements of one case make no sense for another"},
					Help:    []string{"name both types in one case, as in `case A, B:`"},
				})
				continue
			}
			c.stmt(s)
		}
		if body == 0 || !c.terminates(c.tree.ListAt(cn.B, body-1)) {
			open = true
		}
		if o := c.info.Objects[obj]; obj != 0 && o.Used && !amp && x.mode != modeInvalid && o.Type != types.Invalid && !T.IsCopy(o.Type) {
			// This case takes what the value holds out of it. Said once.
			c.info.Aux[guard] = SwitchTakes
			if place && !taken {
				taken = true
				y := x
				y.node = value
				c.consume(&y, unwrapping)
			}
		}
		if obj != 0 {
			used = used || c.info.Objects[obj].Used || c.info.Objects[obj].Type == types.Invalid
			c.info.Objects[obj].Used = true
		}
		c.closeScope()
	}
	if bind != 0 {
		c.info.TypeOf[bind] = x.typ
		if !used && x.mode != modeInvalid {
			c.report(diag.Diagnostic{
				Code:    diag.UnusedVariable,
				Message: "variable `" + c.tree.Name(bind) + "` is declared and never used",
				Primary: diag.Label{Span: c.span(bind), Text: "no case reads `" + c.tree.Name(bind) + "`"},
				Fixes:   []diag.Fix{{Span: source.Span{Start: c.span(bind).Start, End: c.span(value).Start}, Replacement: "", Text: "switch on the type alone"}},
			})
		}
	}
	exhaustive := defaultAt != 0
	if union && defaultAt == 0 {
		missing := []string{}
		add := ""
		indent := c.indentOf(node)
		// A member that its package does not export has no name here: no case can
		// be written for it, and a `default` takes its place.
		unnamed := []string{}
		for i, have := range covered {
			if member := T.Member(x.typ, i); !have && !T.GivenUp(member) {
				name := c.typeName(member)
				missing = append(missing, "`"+name+"`")
				if T.Kind(member) == types.KindNamed && T.Package(member) >= 0 && c.hidden(T.Name(member), T.Package(member)) {
					unnamed = append(unnamed, "`"+name+"`")
					continue
				}
				add += indent + "case " + name + ":\n"
			}
		}
		adding := "add the missing cases"
		if len(unnamed) > 0 {
			add += indent + "default:\n"
			adding = "add a `default`: " + list(unnamed) + " cannot be named outside " + pick(len(unnamed) == 1, "its package", "their package")
		}
		exhaustive = len(missing) == 0
		if !exhaustive {
			end := n.Span.End
			d := diag.Diagnostic{
				Code:    diag.NotExhaustive,
				Message: "this type switch does not cover every member of `" + c.typeName(x.typ) + "`",
				Primary: diag.Label{Span: c.span(guard), Text: "no case for " + list(missing)},
				Notes:   []string{"a type switch over a union has a case for every member, or a `default`; that is how the compiler shows every place a new member has to be dealt with"},
			}
			// With empty cases the switch can reach its end. That changes nothing when it
			// could before; otherwise the code after it may have to change too.
			if lineStart := c.lineStart(end - 1); open && lineStart >= 0 {
				d.Fixes = []diag.Fix{{Span: source.Span{Start: lineStart, End: lineStart}, Replacement: add, Text: adding, Choice: true}}
			} else if len(unnamed) > 0 {
				d.Help = []string{"add a `default:`; " + list(unnamed) + " cannot be named outside " + pick(len(unnamed) == 1, "its package", "their package")}
			} else {
				d.Help = []string{"add a case for " + list(missing) + ", or a `default:`"}
			}
			c.report(d)
			c.info.Aux[node] = 2
		}
	}
	if exhaustive || refused {
		// One that was refused is taken to cover every value: whether it does is not known.
		c.info.Aux[node] = 1
	}
	c.leaveTarget()
	c.closeScope()
}

// indentOf returns the white space that starts the line of a node.
func (c *checker) indentOf(node int32) string {
	text := c.tree.File.Text
	start := c.span(node).Start
	for start > 0 && text[start-1] != '\n' {
		start--
	}
	end := start
	for end < len(text) && (text[end] == ' ' || text[end] == '\t') {
		end++
	}
	return text[start:end]
}

// lineStart returns where the line of an offset starts, when nothing but white space
// stands before the offset on that line; otherwise -1.
func (c *checker) lineStart(offset int) int {
	text := c.tree.File.Text
	start := offset
	for start > 0 && (text[start-1] == ' ' || text[start-1] == '\t') {
		start--
	}
	if start == 0 || text[start-1] == '\n' {
		return start
	}
	return -1
}
