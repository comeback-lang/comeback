package check

import (
	"sort"
	"strconv"
	"strings"

	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/syntax"
	"github.com/comeback-lang/comeback/internal/types"
)

// Types with type parameters. A type that a package declares with type parameters,
// `type List[T any] struct { ... }`, is a named type that keeps them, and what it is
// declared as is read once, with the type parameters as types. With type arguments,
// `List[int]`, it is an instance, which the table of types makes (see instance.go
// there). A method of such a type is a template, as a function with type parameters
// is: its type parameters are those of its type, under the names that its receiver
// gives them, followed by its own where it has some. The method of an instance is an
// instance of that template for the type arguments of the type.

// namesGenericType reports whether a node is the name of a type that a package
// declares with type parameters.
func (c *checker) namesGenericType(node int32) bool {
	g, ok := c.genericOf(node)
	return ok && c.gdecls[g].isType && (c.gdecls[g].alias || c.gdecls[g].typ != types.Invalid)
}

// instanceType reads a type that is declared with type parameters where it is given
// type arguments, as in `List[int]`: node is the name with its brackets, g the
// declaration, and args are the arguments.
func (c *checker) instanceType(node int32, g int32, args []int32) types.Type {
	T := &c.info.Types
	n := c.tree.Node(node)
	base := c.strip(n.A)
	obj := c.lookup(c.tree.Name(base))
	c.info.Ref[base] = obj
	// Whether the type holds itself is asked where the whole form stands: behind a
	// pointer or a slice it does not.
	indirect := c.indirect
	given, ok := c.typeArgsOf(g, node, args)
	o := c.info.Objects[obj]
	if c.gdecls[g].alias {
		return c.aliasWith(node, obj, given, ok)
	}
	switch {
	case o.state == resolved:
	case o.state == resolving && (indirect > 0 || c.aroundList(obj)):
		// The type refers to itself through a slice or a pointer, or through a list of type
		// parameters, which is fine.
	case c.gdecls[g].state == resolving:
		// Held in place by something that a constraint of the type itself names, as in
		// `type Num[T Addable[T]] struct` with `type Addable[T any] interface { int |
		// Num[int] }`. What the type is declared as is no part of its constraints, and
		// whether it holds itself is asked when every type is known (see holdsItself).
	case o.state == resolving:
		c.recursive(node, obj)
		return types.Invalid
	case indirect > 0:
		// What it is declared as is not needed yet.
	default:
		c.resolve(obj)
	}
	named := c.info.Objects[obj].Type
	c.typeParams(g)
	if !ok || named == types.Invalid || len(given) != len(c.gdecls[g].params) {
		// A wrong number of type arguments is reported when they are checked.
		return types.Invalid
	}
	t := T.Instance(named, given)
	if _, written := c.typeAt[t]; !written {
		// One that an alias with type parameters stands for is written where the alias
		// is used. That of any other alias is written in the declaration, which is
		// read on its own as well.
		if at := c.inPlaceOf; at == 0 {
			c.typeAt[t] = node
		} else if k := c.tree.Node(at).Kind; k == syntax.NodeInstance || k == syntax.NodeIndex {
			c.typeAt[t] = at
		}
	}
	if c.typesDone && c.tooDeepType(node) {
		return types.Invalid
	}
	c.names(t)
	return t
}

// asDeclared returns how a function or a type over the declared type obj would be
// written: the list of type parameters to declare, brackets included, and the type
// with them as its type arguments, as in `[T any]` and `box.Box[T]`. For a type
// without type parameters the list is empty and the type is written, the name as the
// program wrote it.
func (c *checker) asDeclared(obj int32, written string) (string, string) {
	o := c.info.Objects[obj]
	if o.generic == 0 || o.state == resolved && o.Type == types.Invalid {
		return "", written
	}
	c.typeParams(o.generic - 1)
	s := c.tree.Node(c.gdecls[o.generic-1].node)
	names, _ := c.typeParamNames(o.generic - 1)
	return c.tree.File.Slice(c.brackets(c.span(s.A).End, s.C, s.Span.End)), written + "[" + names + "]"
}

// bareType reports the name of a type with type parameters that is written without
// type arguments: it is no type until it has them.
func (c *checker) bareType(node int32, obj int32) {
	o := c.info.Objects[obj]
	list, said := c.typeParamNames(o.generic - 1)
	count := len(c.gdecls[o.generic-1].params)
	each := "a type for " + said
	if count > 1 {
		each = "a type for each of " + said
	}
	d := diag.Diagnostic{
		Code:    diag.TypeArgCount,
		Message: "`" + c.text(node) + "` is no type without its type arguments",
		Primary: diag.Label{Span: c.span(node), Text: "`" + o.Name + "` of what?"},
		Related: []diag.Label{{Span: c.span(o.Ident), Text: "`" + o.Name + "` is declared with " + counted(count, "type parameter") + " here"}},
		Notes:   []string{"a type with type parameters stands for one type for each list of type arguments, and is written with all of them wherever it is used as a type"},
		Help:    []string{"write the type arguments in brackets: `" + c.text(node) + "[" + list + "]`, with " + each},
	}
	if o.Name == "Cursor" && c.at >= 0 && c.isArena(obj) {
		d.Help = append(d.Help, "or make a cursor, with `"+c.arenaName()+".CursorOf(g, r)`, of a graph and the Ref of a value in it")
	}
	if o.Pkg >= 0 && c.isSync(o.Pkg) && isLock("sync."+o.Name) {
		c.bareLock(&d, node, obj)
	}
	if c.depth > 0 && c.fn < 0 {
		// `type Names = List`: another name for the type with its parameters. Inside a
		// function no type takes type parameters yet.
		in := c.opened[c.depth-1]
		if spec := c.tree.Node(c.info.Objects[in].spec); c.isAlias(in) && spec.C == 0 && c.strip(spec.B) == node {
			own, taken := c.asDeclared(obj, c.text(node))
			d.Help = append(d.Help, "or give the alias type parameters of its own: `type "+c.info.Objects[in].Name+own+" = "+taken+"`")
		}
	}
	c.report(d)
}

// tooDeepType reports an instance of a type that passed a limit (see types.Deep): at is
// where the program asked. It reports whether there was one. Such an instance is made of
// nothing, so that no later pass follows what it would hold.
func (c *checker) tooDeepType(at int32) bool {
	return c.tooDeepTypeBy(at, types.Selection{}, -1)
}

// beyond says how a type passes the limit on type arguments (see types.Beyond).
func (c *checker) beyond(t types.Type) string {
	if c.info.Types.Depth(t) > types.MaxDepth {
		return "more than " + strconv.Itoa(types.MaxDepth) + " types deep"
	}
	return "made of more than " + strconv.Itoa(types.MaxParts) + " types"
}

// beyondIn returns the type argument of an instance that passes the limit, or the instance
// where none does: too many instances were asked for on the way to it then.
func (c *checker) beyondIn(instance types.Type) types.Type {
	T := &c.info.Types
	args := T.TypeArgs(instance)
	for _, t := range args {
		if T.Beyond(t) {
			return t
		}
	}
	return instance
}

// tooDeepTypeIn is tooDeepType for a type that the body of an instance passed the
// limit with: index is the instance. Where it is a method, the report says that the
// body makes an instance of the method's own type that is deeper than its receiver:
// the program asks for such a method by storing a value in an interface, or by making
// a value that has a cleanup method, and each instance of the method then asks for
// the next. The report stands where the program asked for the first of them.
func (c *checker) tooDeepTypeIn(index int32) bool {
	if c.info.Types.Deep() == types.Invalid {
		return false
	}
	file := c.file
	at := c.askedRoot(index)
	if at == 0 {
		at = c.tree.Node(c.info.Funcs[c.info.Funcs[index].Of-1].Decl).A
	}
	c.from(at)
	said := c.tooDeepTypeBy(at, types.Selection{}, index)
	c.enterFile(file)
	return said
}

// tooDeepTypeBy is tooDeepType for a type argument that the signature of a method
// passed the limit with, when by is a method (see deepBy). One declaration is reported
// once: what follows from the first report is the same mistake seen from another place.
// in is the instance whose body made the type, or -1 (see tooDeepTypeIn).
func (c *checker) tooDeepTypeBy(at int32, by types.Selection, in int32) bool {
	found := false
	for c.info.Types.Deep() != types.Invalid {
		c.tooDeepOnce(at, by, in)
		c.info.Types.NextDeep()
		found = true
	}
	return found
}

// tooDeepOnce is tooDeepTypeBy for one instance that passed a limit. No type that led to it
// comes back on the way without end: a declaration that asks for itself so is refused where
// it stands (see tellEndless).
func (c *checker) tooDeepOnce(at int32, by types.Selection, in int32) {
	T := &c.info.Types
	deep := T.Deep()
	c.deepSeen = true
	said := c.manySaid
	for _, t := range T.AskedAfter(deep) {
		said = said || c.deepSaid[T.Origin(t)]
	}
	if said {
		return
	}
	c.deepSaid[T.Origin(deep)] = true
	d := c.ledTooFar(at, T.AskedAfter(deep))
	origin := T.Origin(deep)
	name := T.Name(origin)
	shown := bothEnds(T.String(deep))
	if by.Kind == types.MethodSel {
		passed := c.beyondIn(deep)
		d.Primary.Text = "the signature of the method `" + by.Method.Name + "` asks for an instance of `" + name + "` that " + pick(T.Depth(passed) > types.MaxDepth, "deep", "large")
		d.Notes = []string{
			"the method belongs to `" + bothEnds(T.String(by.Recv)) + "`, and its signature names a type that is deeper than the type it belongs to",
			"the instance that passed the limit is `" + shown + "`",
			"every type that a signature names is made when the method is asked for, and a type argument may be at most " + strconv.Itoa(types.MaxDepth) + " types deep, and made of at most " + strconv.Itoa(types.MaxParts),
		}
		d.Help = []string{"use the method on a value whose type is less deep"}
	}
	if in >= 0 && by.Kind != types.MethodSel && c.info.Funcs[c.info.Funcs[in].Of-1].Method {
		g := c.info.Funcs[c.info.Funcs[in].Of-1]
		owner, makes := name, "that is deeper than the one the method belongs to"
		if recv := c.gdecls[g.generic-1].recv; recv != 0 && c.gdecls[recv-1].name != name {
			owner, makes = c.gdecls[recv-1].name, "whose type argument holds the type the method belongs to"
		}
		every := "one `" + g.Name + "` is made for each instance of `" + owner + "` that is stored in an interface value, or that one is asked for, since a call through the interface may reach it"
		if g.Name == "cleanup" {
			every = "one `cleanup` is made for each instance of `" + owner + "` that the program makes a value of, since it runs wherever such a value dies"
		}
		d.Primary.Text = "this asks for the method `" + g.Name + "` of an instance of `" + owner + "`, which asks for the same method of a deeper one each time"
		d.Related = append(d.Related, diag.Label{Span: c.span(c.tree.Node(g.Decl).A), Text: "the body of `" + g.Name + "` makes an instance of `" + name + "` " + makes})
		d.Notes = []string{
			"the instance that passed the limit is `" + shown + "`",
			every + "; a body that makes a deeper instance then asks for the method of that one, and so on without end",
		}
		d.Help = []string{"make no instance of `" + name + "` in `" + g.Name + "` whose type argument is the type of the receiver or holds it"}
	}
	c.report(d)
}

// bothEnds returns what a message shows of a type: all of it, or its two ends where it is
// long.
func bothEnds(text string) string {
	if len(text) > 60 {
		return text[:28] + " ... " + text[len(text)-28:]
	}
	return text
}

// firstOf writes the first three instances of a chain, for a message.
func (c *checker) firstOf(led []types.Type) string {
	steps := []string{}
	for i := 0; i < len(led) && i < 3; i++ {
		steps = append(steps, "`"+bothEnds(c.typeName(led[i]))+"`")
	}
	return strings.Join(steps, ", then ")
}

// ledTooFar is the message for an instance that passed a limit: led has the instances that
// led to it, each made with the one after it, and the instance itself at the end. The first
// is one that the program wrote, at the node at.
func (c *checker) ledTooFar(at int32, led []types.Type) diag.Diagnostic {
	T := &c.info.Types
	deep := led[len(led)-1]
	name, passed := T.Name(T.Origin(deep)), c.beyondIn(deep)
	if passed == deep {
		return c.tooMany(at, led)
	}
	depth, parts := strconv.Itoa(types.MaxDepth), strconv.Itoa(types.MaxParts)
	d := diag.Diagnostic{
		Code:    diag.TypeTooDeep,
		Message: "`" + name + "` is asked for with a type argument that is " + c.beyond(passed),
		Primary: diag.Label{Span: c.span(at), Text: "this leads to an instance of `" + name + "` with a type argument of that size"},
		Notes:   []string{},
		Help:    []string{"declare a type of its own, without type parameters, for a part of the type argument: a declared type counts as one"},
	}
	if len(led) > 1 {
		d.Notes = append(d.Notes, "the instances start with "+c.firstOf(led)+", each asked for by what the one before it is made of")
	} else if c.typeAt[deep] == at {
		d.Primary.Text = "the type argument is written here, with every alias in it replaced by the type that it stands for"
	}
	d.Notes = append(d.Notes, "an instance of a type is made of what the type is declared as, with the type arguments in place, and a type argument may be at most "+depth+" types deep, and made of at most "+parts)
	return d
}

// tooMany is ledTooFar where there are too many instances. In the declaration of a type
// with type parameters these are the ones that it leads to whatever its type arguments are.
func (c *checker) tooMany(at int32, led []types.Type) diag.Diagnostic {
	c.manySaid = true
	T := &c.info.Types
	in := c.declaredAround(at)
	limit, all := strconv.Itoa(types.MaxLed), strconv.Itoa(types.MaxKnown)
	if T.NumInstances() > types.MaxInstances {
		all = strconv.Itoa(types.MaxInstances)
	}
	d := diag.Diagnostic{
		Code:    diag.TypeTooDeep,
		Message: "the types of this program lead to more than " + all + " instances",
		Primary: diag.Label{Span: c.span(at), Text: "this one leads to others, and each of these to more"},
		Notes: []string{
			"some of them are " + c.firstOf(led) + ", each asked for by what the one before it is made of",
			"an instance of a type is made of what the type is declared as, with the type arguments in place, and each instance that this names is made too; a declaration may lead to at most " + limit + " of one type with its own type parameters in them, and a program to at most " + strconv.Itoa(types.MaxKnown) + " without type parameters in them and " + strconv.Itoa(types.MaxInstances) + " in all",
		},
		Help: []string{"hold fewer different instances: each list of type arguments makes a type of its own, also one that has the same types in another order"},
	}
	if !T.Mentions(led[0]) || T.NumInstances() > types.MaxInstances {
		return d
	}
	if in == types.Invalid {
		d.Message = "`" + T.Name(T.Origin(led[len(led)-1])) + "` is asked for with more than " + limit + " lists of type arguments over one type parameter"
		return d
	}
	name := T.Name(in)
	d.Message = "the declaration of `" + name + "` leads to more than " + limit + " instances of `" + T.Name(T.Origin(led[len(led)-1])) + "`"
	if in == T.Origin(led[0]) {
		d.Help = []string{"hold an instance that asks for no other: the type itself with its own type parameters in their order, as in `" + c.heldWith(in, in) + "`"}
	}
	return d
}

// ownParams writes the type parameters of a type as its declaration names them.
func (c *checker) ownParams(origin types.Type) string {
	names := []string{}
	for _, p := range c.info.Types.TypeParams(origin) {
		names = append(names, c.info.Types.String(p))
	}
	return strings.Join(names, ", ")
}

// heldWith writes the instance of a type for the type parameters of the declaration in, in
// a form that a value of its own kind can hold: a struct holds another one of its type
// behind a pointer, and what a slice, a function or an interface names is held by nothing.
func (c *checker) heldWith(t types.Type, in types.Type) string {
	T := &c.info.Types
	written := T.Name(t) + "[" + c.ownParams(in) + "]"
	switch T.Under(t) {
	case types.KindSlice, types.KindMap, types.KindFunc, types.KindInterface:
		return written
	}
	return "*" + written + "?"
}

// tellEndless reports the declarations that ask for instances of themselves without end,
// once every type is declared: each circle once, at the name of the declaration that is
// refused for it (see types.Endless). It reports whether instances had been held back, which
// are made now.
func (c *checker) tellEndless() bool {
	held := c.info.Types.HeldBack()
	for _, circle := range c.info.Types.Endless() {
		c.withoutEnd(circle)
		c.endlessSaid = true
	}
	return held
}

// maxSteps is how many instances on the way round a message shows where they are written.
const maxSteps = 6

// withoutEnd reports one circle of declarations that ask for each other with larger and
// larger type arguments: it starts at the declaration that is refused, with a step that
// makes a type argument larger.
func (c *checker) withoutEnd(circle []types.Step) {
	T := &c.info.Types
	origin := circle[0].In
	c.deepSeen, c.deepSaid[origin] = true, true
	at := c.tree.Node(T.Decl(origin)).A
	s := c.enterPackage(at)
	name := T.Name(origin)
	d := diag.Diagnostic{
		Code:    diag.TypeTooDeep,
		Message: "`" + name + "` asks for instances of itself without end",
		Primary: diag.Label{Span: c.span(at), Text: "every instance of `" + name + "` leads to another one, with a larger type argument"},
		Notes:   []string{},
		Help:    []string{"hold an instance whose type argument does not grow: the type itself with its own type parameters, as in `" + c.heldWith(origin, origin) + "`"},
	}
	// The way may lead through one instance twice, by two of its type arguments.
	given := map[types.Type]string{}
	asked := []types.Step{}
	for _, step := range circle {
		if given[step.By] == "" {
			asked = append(asked, step)
			given[step.By] = c.askedWith(step)
		} else {
			given[step.By] += ", and with " + c.givenIn(step)
		}
	}
	for i, step := range asked {
		if i == maxSteps {
			d.Notes = append(d.Notes, "the way back to `"+name+"` leads through "+strconv.Itoa(len(asked))+" instances, of which the first "+strconv.Itoa(maxSteps)+" are shown")
			break
		}
		d.Related = append(d.Related, diag.Label{Span: c.span(c.writtenAt(step.By)), Text: given[step.By]})
	}
	if shown := c.wayRound(circle); len(shown) > 0 {
		d.Notes = append(d.Notes, "`"+shown[0]+"` leads to `"+shown[1]+"`, that one to `"+shown[2]+"`, and so on: each is a type of its own that would have to be made")
	}
	d.Notes = append(d.Notes, "an instance of a type is made of what the type is declared as, with the type arguments in place, and every instance that this names is made too")
	if through := T.Origin(circle[0].By); through != origin {
		// The declaration asks for another type, which leads back to it.
		other := T.Name(through)
		d.Help = []string{"ask for `" + other + "` with the type parameters of `" + name + "` as they are, and with no type that is made of them"}
		if len(T.TypeParams(through)) == len(T.TypeParams(origin)) {
			d.Help = []string{"ask for `" + other + "` with a type argument that does not grow: the type parameters of `" + name + "` as they are, as in `" + c.heldWith(through, origin) + "`"}
		}
	}
	c.report(d)
	c.leave(s)
}

// askedWith says what one step of a circle does, for the place where it is written.
func (c *checker) askedWith(step types.Step) string {
	T := &c.info.Types
	through := ""
	if led := T.AskedAfter(step.By); c.typeAt[step.By] == 0 && len(led) > 1 {
		// An interface that embeds another one lists what that one does.
		through = "through `" + bothEnds(c.typeName(led[0])) + "`, "
	}
	return through + "`" + T.Name(step.In) + "` asks for " + article(T.Name(T.Origin(step.By))) + " with " + c.givenIn(step)
}

// givenIn says what type argument a step is about.
func (c *checker) givenIn(step types.Step) string {
	arg := "`" + bothEnds(c.typeName(c.info.Types.TypeArgs(step.By)[step.At])) + "`"
	if step.Grows {
		return arg + ", which holds `" + c.typeName(step.From) + "` and is larger"
	}
	return arg + " as it is"
}

// wayRound writes the instance that a circle starts at, with its own type parameters for
// type arguments, and the ones that it comes back to after one time round and after two;
// nothing where these are too long to be written. None of them is made for it.
func (c *checker) wayRound(circle []types.Step) []string {
	T := &c.info.Types
	origin := circle[0].In
	args := []string{}
	for _, p := range T.TypeParams(origin) {
		args = append(args, T.String(p))
	}
	shown := []string{bothEnds(T.Name(origin) + "[" + strings.Join(args, ", ") + "]")}
	for len(shown) < 3 {
		for _, step := range circle {
			longest := 0
			for _, arg := range args {
				longest = max(longest, len(arg))
			}
			next := []string{}
			T.ShowAs(T.TypeParams(step.In), args)
			for _, t := range T.TypeArgs(step.By) {
				if T.Parts(t)*longest > types.MaxParts {
					T.ShowAsDeclared()
					return []string{}
				}
				next = append(next, T.String(t))
			}
			T.ShowAsDeclared()
			args = next
		}
		shown = append(shown, bothEnds(T.Name(origin)+"["+strings.Join(args, ", ")+"]"))
	}
	return shown
}

// writtenAt returns where the program wrote an instance, or, for one that it did not
// write, the first one that led to it. One that nobody wrote stands at its declaration.
func (c *checker) writtenAt(t types.Type) int32 {
	T := &c.info.Types
	if at, written := c.typeAt[t]; written {
		return at
	}
	first := T.AskedAfter(t)[0]
	if at, written := c.typeAt[first]; written {
		return at
	}
	return c.tree.Node(T.Decl(T.Origin(first))).A
}

// mention is an instance that the program writes and that leads to one which passed a
// limit: in is the type with type parameters whose declaration it is written in, or
// Invalid, and own says that a way leads there which passes through no other such
// declaration, so that what is wrong is wrong here.
type mention struct {
	typ  types.Type
	node int32
	in   types.Type
	own  bool
	far  int
	text string
}

// tellTooLarge reports the instances that passed a limit while the declarations of types
// were read, once every type is declared: each where the program wrote the instance that
// leads to it. Many may lead to one, a type that holds such a type among them. So it is
// told in the declaration that makes the type argument too large, whatever the type
// arguments of that one are, and what leads through a declaration that was reported
// follows from that. Which of them are told does not depend on the order of the
// declarations. Where all lead through one another, as those that turn three type
// arguments round do, the first is told: a declaration with type parameters before anything
// else, and then the one with the shortest way.
func (c *checker) tellTooLarge() {
	T := &c.info.Types
	large := T.AllDeep()
	if len(large) == 0 {
		return
	}
	c.deepSeen = true
	if c.tellTooMany(large) {
		return
	}
	asks, askers := c.whoAsks()
	list := []mention{}
	guilty := map[types.Type]bool{}
	all := nearest(T, askers, large, map[types.Type]bool{})
	add := func(t types.Type, node int32) {
		m := mention{typ: t, node: node, in: c.declaredAround(node), far: all[t], text: T.String(t)}
		list = append(list, m)
		if m.in != types.Invalid {
			guilty[m.in] = true
		}
	}
	for i := 0; i < T.NumInstances(); i++ {
		t := T.InstanceAt(i)
		if _, leads := all[t]; !leads {
			continue
		}
		if node, written := c.typeAt[t]; written {
			add(t, node)
		} else if T.AskedAfter(t)[0] == t {
			add(t, c.writtenAt(t))
		}
	}
	apart := nearest(T, askers, large, guilty)
	for i := range list {
		_, list[i].own = apart[list[i].typ]
	}
	sort.SliceStable(list, func(i int, j int) bool {
		a, b := list[i], list[j]
		switch {
		case a.own != b.own:
			return a.own
		case (a.in != types.Invalid) != (b.in != types.Invalid):
			return a.in != types.Invalid
		case a.far != b.far:
			return a.far < b.far
		case a.text != b.text:
			return a.text < b.text
		}
		return a.node < b.node
	})
	file := c.file
	left := nearest(T, askers, large, c.deepSaid)
	for _, m := range list {
		if _, leads := left[m.typ]; !leads || c.deepSaid[m.in] {
			continue
		}
		c.from(m.node)
		c.report(c.ledTooFar(m.node, wayTo(asks, left, m.typ)))
		if m.in == types.Invalid {
			c.deepSaid[T.Origin(m.typ)] = true
		} else {
			c.deepSaid[m.in] = true
		}
		left = nearest(T, askers, large, c.deepSaid)
	}
	c.enterFile(file)
}

// tellTooMany is tellTooLarge for a program with too many instances. It is told once, for
// the first declaration in the alphabet that leads to so many (see types.TooMany), and
// alone: not all instances were made, so what else is wrong with them is not known. It reports whether
// there was one, or was before.
func (c *checker) tellTooMany(large []types.Type) bool {
	T := &c.info.Types
	first, at, name := types.Invalid, int32(0), ""
	for _, x := range large {
		if c.beyondIn(x) != x {
			continue
		}
		node := c.writtenAt(x)
		by := T.Name(c.declaredAround(node))
		if first == types.Invalid || by < name {
			first, at, name = x, node, by
		}
	}
	if first != types.Invalid && c.endlessSaid {
		// How many were made before a circle was closed depends on the order in which its
		// declarations were read. The circle is what is wrong.
		c.manySaid = true
	}
	if first != types.Invalid && !c.manySaid {
		file := c.file
		led := T.AskedAfter(first)
		if way := T.TooMany(); len(way) > 0 {
			led, at = way, c.writtenAt(way[0])
		}
		c.from(at)
		c.report(c.tooMany(at, led))
		c.enterFile(file)
	}
	return c.manySaid
}

// whoAsks returns, for every instance, the ones that it asks for, and the ones that ask
// for it.
func (c *checker) whoAsks() (map[types.Type][]types.Type, map[types.Type][]types.Type) {
	T := &c.info.Types
	asks, askers := map[types.Type][]types.Type{}, map[types.Type][]types.Type{}
	note := func(x types.Type, y types.Type) {
		to, from := asks[x], askers[y]
		to, from = append(to, y), append(from, x)
		asks[x], askers[y] = to, from
	}
	for i := 0; i < T.NumInstances(); i++ {
		x := T.InstanceAt(i)
		named := T.AsksFor(x)
		for _, y := range named {
			note(x, y)
		}
		if by := T.Asker(x); by != types.Invalid {
			// One that is made again may be made with others than before.
			note(by, x)
		}
	}
	return asks, askers
}

// nearest returns how many steps it is from each instance to the nearest one that passed a
// limit, for those that lead to one without passing through an instance of a type in not.
func nearest(T *types.Table, askers map[types.Type][]types.Type, large []types.Type, not map[types.Type]bool) map[types.Type]int {
	far, list := map[types.Type]int{}, []types.Type{}
	reach := func(x types.Type, steps int) {
		if _, met := far[x]; !met && !not[T.Origin(x)] {
			far[x] = steps
			list = append(list, x)
		}
	}
	for _, x := range large {
		reach(x, 0)
	}
	for at := 0; at < len(list); at++ {
		for _, by := range askers[list[at]] {
			reach(by, far[list[at]]+1)
		}
	}
	return far
}

// wayTo returns the shortest way from an instance to one that passed a limit: far is what
// nearest returned.
func wayTo(asks map[types.Type][]types.Type, far map[types.Type]int, from types.Type) []types.Type {
	way := []types.Type{from}
	for at := from; far[at] > 0; {
		for _, next := range asks[at] {
			if steps, leads := far[next]; leads && steps == far[at]-1 {
				at = next
				break
			}
		}
		way = append(way, at)
	}
	return way
}

// declaredAround returns the type with type parameters whose declaration holds node, or
// Invalid.
func (c *checker) declaredAround(node int32) types.Type {
	for _, g := range c.gdecls {
		if !g.isType || g.typ == types.Invalid || c.fileOf(g.node) != c.fileOf(node) {
			continue
		}
		if whole, at := c.span(g.node), c.span(node); whole.Start <= at.Start && at.End <= whole.End {
			return g.typ
		}
	}
	return types.Invalid
}

// receiverList checks the list that the receiver of a method writes after its type,
// as in `func (l List[T]) Len() int`, and gives the method its type parameters: those
// of the type, under the names of the list. fi is the method, obj its type, base the
// name of the type in the receiver, and with says whether a list is written: whole is
// then the type with its list, and listed are the entries. It reports whether the
// method can be declared.
func (c *checker) receiverList(fi int32, obj int32, base int32, with bool, whole int32, listed []int32) bool {
	o := c.info.Objects[obj]
	mg := c.info.Funcs[fi].generic
	if o.generic == 0 {
		if with {
			c.namesOnly = true
			c.takesNone(whole, listed)
			c.namesOnly = false
		}
		return !with
	}
	if mg == 0 {
		// A method without a body, which was reported.
		return false
	}
	c.typeParams(o.generic - 1)
	params := c.gdecls[o.generic-1].params
	list, said := c.typeParamNames(o.generic - 1)
	method := c.info.Funcs[fi].Name
	declared := diag.Label{Span: c.span(o.Ident), Text: "`" + o.Name + "` is declared with " + counted(len(params), "type parameter") + " here"}
	names := "the list after the type of a receiver names the type parameters of the type for the method; it chooses no instance: a method is declared for every instance of its type at once"
	if !with {
		c.report(diag.Diagnostic{
			Code:    diag.ReceiverTypeParams,
			Message: "the receiver of `" + method + "` does not name the type parameters of `" + o.Name + "`",
			Primary: diag.Label{Span: c.span(base), Text: "`" + o.Name + "` is no type without " + said},
			Related: []diag.Label{declared},
			Notes:   []string{names},
			Fixes:   []diag.Fix{{Span: source.Span{Start: c.span(base).End, End: c.span(base).End}, Replacement: "[" + list + "]", Text: "name the type parameters"}},
		})
		return false
	}
	brackets := source.Span{Start: c.span(base).End, End: c.span(whole).End}
	if len(listed) != len(params) {
		c.report(diag.Diagnostic{
			Code:    diag.ReceiverTypeParams,
			Message: "`" + o.Name + "` has " + counted(len(params), "type parameter") + ", but the receiver of `" + method + "` names " + strconv.Itoa(len(listed)),
			Primary: diag.Label{Span: brackets, Text: "expected " + counted(len(params), "name")},
			Related: []diag.Label{declared},
			Notes:   []string{names},
			Fixes:   []diag.Fix{{Span: brackets, Replacement: "[" + list + "]", Text: "name the type parameters as the type does"}},
		})
		return false
	}
	for i, entry := range listed {
		e := c.tree.Node(entry)
		param := c.info.Types.String(params[i])
		if e.Kind != syntax.NodeIdent {
			c.report(diag.Diagnostic{
				Code:    diag.ReceiverTypeParams,
				Message: "the receiver of `" + method + "` writes `" + c.text(entry) + "` where it names the type parameter `" + param + "` of `" + o.Name + "`",
				Primary: diag.Label{Span: c.span(entry), Text: "expected a name"},
				Related: []diag.Label{declared},
				Notes:   []string{names},
				Fixes:   []diag.Fix{{Span: brackets, Replacement: "[" + list + "]", Text: "name the type parameters as the type does"}},
			})
			return false
		}
		name := c.tree.Name(entry)
		if name == "_" {
			continue
		}
		found := c.lookup(name)
		if found == 0 || (c.info.Objects[found].Kind != ObjType && c.info.Objects[found].Kind != ObjGeneric) {
			continue
		}
		d := diag.Diagnostic{
			Code:    diag.ReceiverTypeParams,
			Message: "the receiver of `" + method + "` gives the type parameter `" + param + "` of `" + o.Name + "` the name `" + name + "`, which is a type",
			Primary: diag.Label{Span: c.span(entry), Text: "in `" + method + "` this would be a new name for `" + param + "`, and no longer the type `" + name + "`"},
			Related: []diag.Label{declared},
			Notes:   []string{names},
			Help:    []string{"name the type parameter as the type does: `" + o.Name + "[" + list + "]`; a method for one instance only is written as a function that takes " + article(c.text(whole))},
		}
		if at := c.info.Objects[found].Ident; at != 0 {
			d.Related = append(d.Related, diag.Label{Span: c.span(at), Text: "the type `" + name + "` is declared here"})
		}
		c.report(d)
		return false
	}
	c.gdecls[mg-1].recv = o.generic
	c.gdecls[mg-1].names = listed
	return true
}

// ownTypeParams returns how many type parameters a method declares itself, after
// those of its type.
func (c *checker) ownTypeParams(fi int32) int32 {
	decl := c.tree.Node(c.info.Funcs[fi].Decl)
	if decl.B == 0 || c.tree.Node(decl.B).D == 0 {
		return 0
	}
	list := c.tree.Node(decl.B).D
	count := int32(0)
	for i := 0; i < c.tree.ListLen(list); i++ {
		if e := c.tree.Node(c.tree.ListAt(list, i)); e.Kind == syntax.NodeTypeParam {
			count += int32(c.tree.ListLen(e.A))
		}
	}
	return count
}

// methodFunc returns the function that a method found by a lookup is: for a method
// of a type with type parameters, the instance of the method for the type arguments
// of the type it was found on. A method with type parameters of its own is no
// function until it has those too: see methodPartial.
func (c *checker) methodFunc(sel types.Selection, at int32) int32 {
	if !sel.Method.Generic || sel.Method.Own > 0 {
		return sel.Method.Func
	}
	c.resolve(c.info.Funcs[sel.Method.Func].Object)
	inst := c.instFunc(sel.Method.Func, c.info.Types.TypeArgs(sel.Recv))
	c.deepBy(sel, at)
	return inst
}

// deepBy reports a type argument that passed the limit while a method of an instance
// was given its signature: a method such as
// `Wrap() List[List[T]]` asks for a type two deeper than its receiver. at is where the
// program names the method. Where it names it nowhere (a value stored in an interface
// has all its methods), the report stands where the program first wrote the instance
// whose method it is, and where nobody wrote that one, at the method.
func (c *checker) deepBy(sel types.Selection, at int32) {
	if c.info.Types.Deep() == types.Invalid {
		return
	}
	if at == 0 && c.following > 0 && c.growsIn(c.following-1, sel) {
		c.tooDeepTypeIn(c.following - 1)
		return
	}
	file := c.file
	if at == 0 {
		written, found := c.typeAt[sel.Recv]
		if !found {
			written = c.tree.Node(c.info.Funcs[sel.Method.Func].Decl).A
		}
		at = written
		c.from(at)
	}
	c.tooDeepTypeBy(at, sel, -1)
	c.enterFile(file)
}

// growsIn reports whether the type that a method was found on is deeper than the type
// whose method the instance index is: the body of index then stored a value of a type
// that grew from its own (an instance of its own type, or one of another type that
// holds it), and the method is asked for because of that store.
func (c *checker) growsIn(index int32, sel types.Selection) bool {
	T := &c.info.Types
	inst := c.info.Funcs[index]
	g := c.info.Funcs[inst.Of-1]
	if !g.Method || g.generic == 0 || c.gdecls[g.generic-1].recv == 0 {
		return false
	}
	own, stored := 0, 0
	for _, t := range inst.TArgs {
		own = max(own, T.Depth(t))
	}
	for _, t := range T.TypeArgs(sel.Recv) {
		stored = max(stored, T.Depth(t))
	}
	return stored > own
}

// methodSig returns the signature of a method found by a lookup, as the type it was
// found on has it, once the signature of its declaration is known.
func (c *checker) methodSig(sel types.Selection) types.Type {
	T := &c.info.Types
	c.resolve(c.info.Funcs[sel.Method.Func].Object)
	sig := c.info.Funcs[sel.Method.Func].Sig
	if !sel.Method.Generic || sig == types.Invalid {
		return sig
	}
	sig = T.Subst(sig, T.TypeParams(sel.Recv), T.TypeArgs(sel.Recv))
	c.deepBy(sel, 0)
	return sig
}

// want asks for an instance of a method that the program reaches without naming it.
func (c *checker) want(sel types.Selection) {
	if !sel.Method.Generic || sel.Method.Own > 0 || c.info.Types.Mentions(sel.Recv) {
		return
	}
	c.resolve(c.info.Funcs[sel.Method.Func].Object)
	if c.info.Funcs[sel.Method.Func].Sig == types.Invalid || !c.sound(sel.Method.Func) {
		return
	}
	c.wantedInsts = append(c.wantedInsts, c.instFunc(sel.Method.Func, c.info.Types.TypeArgs(sel.Recv)))
	c.deepBy(sel, 0)
}

// wantMethods asks for the methods of a type whose value is stored in an interface:
// from then on a call through the interface may reach each of them. For an instance
// of a type with type parameters they are instances of its methods, also where the
// type has them through a pointer or an embedded field. A method with type parameters
// of its own is none of them: it implements no method of an interface.
func (c *checker) wantMethods(v types.Type, seen map[types.Type]bool) {
	T := &c.info.Types
	if v == types.Invalid || seen[v] || T.Mentions(v) {
		return
	}
	seen[v] = true
	c.promotesIn(v)
	origin := T.Origin(v)
	for _, m := range T.Methods(v) {
		c.needs(m.Func)
		if origin != types.Invalid {
			c.want(types.Selection{Kind: types.MethodSel, Recv: v, Method: m})
		}
	}
	switch T.Under(v) {
	case types.KindPointer, types.KindShared:
		c.wantMethods(T.Elem(v), seen)
	case types.KindStruct:
		for i := 0; i < T.NumFields(v) && !T.IsCell(v); i++ {
			if f := T.Field(v, i); f.Embedded {
				c.wantMethods(f.Type, seen)
			}
		}
	}
}

// wantCleanups asks for the cleanup method of every instance of a type that the table
// was given since it was last looked at: the compiler calls it wherever a value of
// the instance dies, and no code names it.
func (c *checker) wantCleanups() {
	T := &c.info.Types
	for ; c.seenInsts < T.NumInstances(); c.seenInsts++ {
		t := T.InstanceAt(c.seenInsts)
		if T.Mentions(t) {
			continue
		}
		for _, m := range T.Methods(t) {
			if m.Name == types.Cleanup {
				c.want(types.Selection{Kind: types.MethodSel, Recv: t, Method: m})
			}
		}
	}
}

// lead returns how many of the type parameters of a declaration no list of type
// arguments writes: for a method, those of its type, which the value that the method
// is called on says.
func (c *checker) lead(d genericDecl) int {
	if !d.method || d.recv == 0 {
		return 0
	}
	return len(c.gdecls[d.recv-1].params)
}

// ownNames lists the type parameters that a method declares itself, as they would be
// written in brackets, and as a sentence names them.
func (c *checker) ownNames(g int32) (string, string, int) {
	c.typeParams(g)
	d := c.gdecls[g]
	names, quoted := []string{}, []string{}
	for k, p := range d.params {
		if k < c.lead(d) {
			continue
		}
		names = append(names, c.info.Types.String(p))
		quoted = append(quoted, "`"+c.info.Types.String(p)+"`")
	}
	said := strings.Join(quoted, ", ")
	if k := len(quoted); k > 1 {
		said = strings.Join(quoted[:k-1], ", ") + " and " + quoted[k-1]
	}
	return strings.Join(names, ", "), said, len(names)
}

// methodNeedsTypeArgs reports a method with type parameters of its own that is used
// as a value without type arguments for them: only a call works them out.
func (c *checker) methodNeedsTypeArgs(node int32, sel types.Selection) {
	f := c.info.Funcs[sel.Method.Func]
	list, said, count := c.ownNames(f.generic - 1)
	each := "a type for " + said
	if count > 1 {
		each = "a type for each of " + said
	}
	c.report(diag.Diagnostic{
		Code:    diag.GenericNotValue,
		Message: "`" + c.text(node) + "` is no value without its type arguments",
		Primary: diag.Label{Span: c.span(node), Text: "a method with type parameters of its own, used as a value"},
		Related: []diag.Label{{Span: c.span(c.tree.Node(f.Decl).A), Text: "`" + f.Name + "` is declared with " + counted(count, "type parameter") + " of its own here"}},
		Notes:   []string{"a method with type parameters of its own stands for one method for each list of type arguments, so the value has to say which one it is; cb works the type arguments out only where the method is called"},
		Help:    []string{"write the type arguments in brackets: `" + c.text(node) + "[" + list + "]`, with " + each},
	})
}

// selected records which function a selector selects, once the type arguments of a
// method with type parameters of its own are known: sel is the selector, and inst the
// instance of the method.
func (c *checker) selected(sel int32, inst int32) {
	at := c.info.Sel[sel]
	if at == 0 || c.info.Selections[at].Kind != types.MethodSel {
		return
	}
	c.info.Selections[at].Method.Func = inst
	c.info.Selections[at].Method.Sig = c.info.Funcs[inst].Sig
}

// methodWithList checks a method with type parameters of its own that is given a list
// of type arguments, as in `c.Scale[float64]`: node is the selector with its
// brackets, x what the selector was read as, and args are the arguments. called says
// that the whole is called, which may leave the last type arguments to be worked out
// from the arguments of the call.
//
// The node becomes the selector it holds: from here on it is `c.Scale`, a method that
// is selected, and what its type arguments made of it is recorded with it. Whoever
// reads the tree after the checker finds a selector where a method is called.
func (c *checker) methodWithList(node int32, x operand, args []int32, called bool) operand {
	n := c.tree.Node(node)
	sel := c.strip(n.A)
	gfi := c.info.Objects[x.obj].Func
	g := c.info.Funcs[gfi].generic - 1
	recv, found := c.heldRecv, c.heldSel
	lead := c.partial[sel]
	given, ok := c.typeArgsAfter(g, node, args, lead)
	c.typeParams(g)
	d := c.gdecls[g]
	if !ok || d.state != resolved || len(given) > len(d.params) {
		// Too many arguments are reported when the arguments are checked.
		return invalid()
	}
	whole := c.text(node)
	list := source.Span{Start: c.span(n.A).End, End: c.span(node).End}
	// The node becomes the selector, and keeps its place in the source: a message
	// on it shows the method with its list, as it is written.
	written := c.tree.Nodes[node].Span
	c.tree.Nodes[node] = c.tree.Nodes[sel]
	c.tree.Nodes[node].Span = written
	c.info.Sel[node], c.info.TypeOf[node] = c.info.Sel[sel], c.info.TypeOf[sel]
	if len(given) < len(d.params) && called {
		// The call works out the rest from its arguments.
		c.partial[node] = given
		if !c.receiver(node, recv, found) {
			return invalid()
		}
		return x
	}
	if len(given) < len(d.params) {
		names, _, count := c.ownNames(g)
		c.report(diag.Diagnostic{
			Code:    diag.GenericNotValue,
			Message: "`" + whole + "` is no value without the rest of its type arguments",
			Primary: diag.Label{Span: list, Text: counted(len(args), "type argument") + " for " + counted(count, "type parameter")},
			Related: []diag.Label{{Span: c.span(c.tree.Node(c.info.Funcs[gfi].Decl).A), Text: "`" + c.info.Funcs[gfi].Name + "` is declared with " + counted(count, "type parameter") + " of its own here"}},
			Notes:   []string{"a method with type parameters of its own stands for one method for each list of type arguments, so the value has to say which one it is; the type arguments that a list leaves out are worked out only where the method is called, from the arguments of the call"},
			Help:    []string{"write a type argument for every type parameter: `" + c.text(node) + "[" + names + "]`"},
		})
		return invalid()
	}
	inst := c.instFunc(gfi, given)
	c.info.Inst[node] = inst + 1
	if !c.info.Funcs[inst].Open {
		c.use(c.info.Funcs[inst].Object)
	}
	c.selected(node, inst)
	f := c.info.Funcs[inst]
	if !called {
		// `c.Scale[float64]` as a value: a function that holds c.
		if found.Method.Mode == types.ModeInout && !c.receiver(node, recv, found) {
			return invalid()
		}
		return c.methodValue(node, recv, found.Method.Mode, f.Sig, inst)
	}
	if !c.receiver(node, recv, found) {
		return invalid()
	}
	return operand{mode: modeMethod, typ: c.info.Objects[f.Object].Type, obj: f.Object}
}

// declaredAsParam reports a type with type parameters that is declared as one of them
// and nothing more, as in `type Bare[T any] T`. An instance of it would be a declared
// type over whatever the type argument is, an interface or a pointer among them, and
// the rules on what may have methods are checked once, on the declaration. Go refuses
// the form too.
func (c *checker) declaredAsParam(obj int32, node int32, p types.Type) {
	o := c.info.Objects[obj]
	param := c.typeName(p)
	s := c.tree.Node(c.gdecls[o.generic-1].node)
	list := c.tree.File.Slice(c.brackets(c.span(s.A).End, s.C, s.Span.End))
	if c.isAlias(obj) {
		c.report(diag.Diagnostic{
			Code:    diag.DeclaredAsParam,
			Message: "`" + o.Name + "` is declared as another name for its type parameter `" + param + "`",
			Primary: diag.Label{Span: c.span(node), Text: "`" + o.Name + "` of a type would be that type"},
			Related: []diag.Label{{Span: c.span(c.info.Types.Decl(p)), Text: "`" + param + "` is declared here"}},
			Notes:   []string{"an alias stands for one type, made with its type arguments, as `[]" + param + "` is; this one would be a second way to write each of them"},
			Help:    []string{"write the type itself where `" + o.Name + "[...]` would stand"},
		})
		return
	}
	c.report(diag.Diagnostic{
		Code:    diag.DeclaredAsParam,
		Message: "the type `" + o.Name + "` is declared as its type parameter `" + param + "` alone",
		Primary: diag.Label{Span: c.span(node), Text: "a type parameter is all that `" + o.Name + "` is made of"},
		Related: []diag.Label{{Span: c.span(c.info.Types.Decl(p)), Text: "`" + param + "` is declared here"}},
		Notes:   []string{"a declared type has one shape, and what it may do is checked once, where it is declared: whether it can have methods, how its fields are reached, what a value of it holds. A type that is its type parameter and nothing more would be a struct for one type argument, an interface for another and a pointer for a third"},
		Help:    []string{"give the type a shape of its own that holds the type parameter, as in `type " + o.Name + list + " struct { value " + param + " }`"},
	})
}

// holdsItself reports a declared type that holds itself in place through an instance
// of a type with type parameters, as `type Rec struct { b Box[Rec] }` does where a
// `Box[T]` holds a `T`, and one that holds an instance which holds itself, as `type
// G[T any] struct { x Box[G[int]] }` does. A type that names itself where it is
// declared is reported there (see recursive); what an instance holds is known when
// the instance is made. A type of the circle is then made of nothing, so that no
// later pass follows it without end. A type that is declared over an instance which
// waits for that type is reported here as well (see overItself).
//
// Where ownOnly is set, a type that only holds one that holds itself is passed over: the
// message belongs where the circle is declared, and is told there first.
func (c *checker) holdsItself(obj int32, ownOnly bool) {
	T := &c.info.Types
	o := c.info.Objects[obj]
	if o.Kind != ObjType || o.Ident == 0 || o.Type == types.Invalid || T.Kind(o.Type) != types.KindNamed || o.state != resolved {
		return
	}
	if spec := c.tree.Node(o.spec); spec.Kind != syntax.NodeTypeSpec || spec.Flag&syntax.FlagAlias != 0 {
		return
	}
	if over := c.declaredOver[obj]; over != types.Invalid && !T.Expanded(over) {
		if c.waitsForItself(o.Type) {
			c.overItself(obj)
		}
		return
	}
	chain := c.heldIn(o.Type, map[types.Type]bool{}, []types.Type{})
	if len(chain) == 0 {
		return
	}
	own := chain[0] == o.Type
	for _, t := range chain {
		own = own || t == o.Type
	}
	if ownOnly && !own {
		return
	}
	held := article(c.typeName(chain[0]))
	for i := 1; i < len(chain); i++ {
		held += pick(i == 1, " holds ", ", which holds ") + article(c.typeName(chain[i]))
	}
	// The circle is named from the declared type where it is a part of it, and
	// from the first type that comes back to itself otherwise.
	start := chain[0]
	if own {
		start = o.Type
	}
	message := "type `" + o.Name + "` contains itself"
	if !own {
		message = "type `" + o.Name + "` holds " + article(c.typeName(start)) + ", which contains itself"
	}
	c.from(o.Ident)
	c.report(diag.Diagnostic{
		Code:    diag.RecursiveType,
		Message: message,
		Primary: diag.Label{Span: c.span(o.Ident), Text: article(c.typeName(start)) + " would hold another `" + c.typeName(start) + "`, without end"},
		Notes: []string{
			held + ", each in place",
			"a struct, an array, an optional and a union hold their parts in place, so a type cannot be a part of itself, also not through an instance of a type with type parameters",
		},
		Help: []string{"hold it behind a pointer or in a slice, as in `*" + c.typeName(start) + "?` or `[]" + c.typeName(start) + "`"},
	})
	for _, t := range chain {
		T.Blank(t)
	}
	if own {
		T.SetUnderlying(o.Type, T.Struct([]types.Field{}))
		c.info.Objects[obj].Type = types.Invalid
	}
}

// emptyCircles makes every instance that holds itself in place one that is made of
// nothing, where a mistake was reported: the instances of a type that was reported hold
// themselves as it does, and so may those of a type that is none for another reason,
// which holdsItself passes over.
func (c *checker) emptyCircles() {
	T := &c.info.Types
	if len(c.diags) == 0 && len(c.heldBack) == 0 {
		return
	}
	seen := map[types.Type]bool{}
	for i := 0; i < T.NumInstances(); i++ {
		for {
			circle := c.heldIn(T.InstanceAt(i), seen, []types.Type{})
			if len(circle) == 0 {
				break
			}
			for _, t := range circle {
				T.Blank(t)
			}
			seen = map[types.Type]bool{}
		}
	}
}

// waitsForItself reports whether the declared type t cannot be known before t is, or before
// an instance of t is.
func (c *checker) waitsForItself(t types.Type) bool {
	T := &c.info.Types
	seen := map[types.Type]bool{}
	for by := T.RestsOn(t); by != types.Invalid && !seen[by]; by = T.RestsOn(by) {
		if by == t || T.Origin(by) == t {
			return true
		}
		seen[by] = true
	}
	return false
}

// neverKnown reports a declared type that has no underlying type now that every type was
// read, where nothing was reported. It waits for itself, or for one that does, and
// holdsItself says so where it is declared over an instance. No such type is passed over in
// silence, for what is never known is never checked either.
func (c *checker) neverKnown() {
	T := &c.info.Types
	for obj := 0; obj < len(c.info.Objects) && len(c.diags)+len(c.heldBack) == 0; obj++ {
		o := c.info.Objects[obj]
		if o.Kind == ObjType && o.Ident != 0 && o.state == resolved && !c.isAlias(int32(obj)) && T.Kind(o.Type) == types.KindNamed && T.Underlying(o.Type) == types.Invalid {
			c.overItself(int32(obj))
		}
	}
}

// overItself reports a type that is declared over an instance which cannot be made
// before the type is known, as `type List Chain[List]` is. The type is then made of
// nothing, and what waited for it is made.
func (c *checker) overItself(obj int32) {
	T := &c.info.Types
	o := c.info.Objects[obj]
	over := c.tree.Node(o.spec).B
	written := c.tree.File.Slice(c.span(over))
	c.from(o.Ident)
	list, _ := c.asDeclared(obj, o.Name)
	c.report(diag.Diagnostic{
		Code:    diag.RecursiveType,
		Message: "type `" + o.Name + "` is declared over `" + written + "`, and what " + article(written) + " is depends on `" + o.Name + "`",
		Primary: diag.Label{Span: c.span(over), Text: "this is not known before `" + o.Name + "` is"},
		Related: []diag.Label{{Span: c.span(o.Ident), Text: "`" + o.Name + "` is declared here"}},
		Notes:   []string{"a type that is declared over another has the shape of that type, and an instance of a type with type parameters has its shape once each of its type arguments has one"},
		Help:    []string{"declare a struct, which has a shape of its own, and embed the instance: `type " + o.Name + list + " struct { " + written + " }`"},
	})
	T.SetUnderlying(o.Type, T.Struct([]types.Field{}))
	c.info.Objects[obj].Type, c.refusedOne = types.Invalid, true
}

// heldIn looks, among what a value of the type t holds in place, for a type that
// holds itself, and returns the circle: from that type back to it; an empty list when
// there is none. path holds the named types that led to t, and seen the types that were
// looked into to the end. A type without a name, such as `[2]Row[int]`, may be met again
// on the way round, and leads on to the named type that closes the circle.
func (c *checker) heldIn(t types.Type, seen map[types.Type]bool, path []types.Type) []types.Type {
	T := &c.info.Types
	none := []types.Type{}
	if t == types.Invalid || T.Kind(t) == types.KindParam {
		return none
	}
	for i, before := range path {
		if before == t {
			circle := types.CopyOf(path[i:])
			circle = append(circle, t)
			return circle
		}
	}
	if seen[t] {
		return none
	}
	next := path
	if T.Kind(t) == types.KindNamed {
		next = types.CopyOf(path)
		next = append(next, t)
	}
	u := T.Underlying(t)
	parts := []types.Type{}
	switch T.Kind(u) {
	case types.KindArray, types.KindOptional:
		parts = append(parts, T.Elem(u))
	case types.KindResult:
		parts = append(parts, T.Value(u), T.Err(u))
	case types.KindStruct:
		for i := 0; i < T.NumFields(u); i++ {
			parts = append(parts, T.Field(u, i).Type)
		}
	case types.KindInterface:
		for i := 0; i < T.NumMembers(u); i++ {
			parts = append(parts, T.Member(u, i))
		}
	}
	for _, part := range parts {
		if found := c.heldIn(part, seen, next); len(found) > 0 {
			return found
		}
	}
	seen[t] = true
	return none
}
