package check

import (
	"strconv"
	"strings"

	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/source"
	"github.com/comeback-lang/comeback/internal/syntax"
	"github.com/comeback-lang/comeback/internal/types"
)

// Instances of functions. A function that is declared with type parameters is a
// template: its signature and its body are checked once, as they are written. Where
// the program gives it type arguments, `Map[int, string]`, the checker makes an
// instance: an entry of Funcs with a signature of its own, found again by the template
// and the type arguments, so that two mentions of `Map[int, string]` are one function.
// A call of an instance is checked like the call of any function, against the
// parameters of the instance.

// genericFunc reports whether a node names a function with type parameters, and
// returns its entry. It declares and uses nothing: the one who asks reads the name as
// an expression next.
func (c *checker) genericFunc(node int32) (int32, bool) {
	node = c.strip(node)
	if c.tree.Node(node).Kind == syntax.NodeSelector {
		c.qualify(node)
	}
	if c.tree.Node(node).Kind != syntax.NodeIdent {
		return 0, false
	}
	obj := c.lookup(c.tree.Name(node))
	if obj == 0 {
		return 0, false
	}
	o := c.info.Objects[obj]
	if o.Kind != ObjFunc || !c.info.Funcs[o.Func].Template() {
		return 0, false
	}
	return o.Func, true
}

// valueWithList reports a name with a list in brackets that stands where a type is
// expected and names no type, as in `var f Id[int]` for a function `Id`. It reports
// whether it did.
func (c *checker) valueWithList(node int32) bool {
	n := c.tree.Node(node)
	base := c.strip(n.A)
	if c.tree.Node(base).Kind != syntax.NodeIdent {
		return false
	}
	obj := c.lookup(c.tree.Name(base))
	if obj == 0 || c.info.Objects[obj].Kind == ObjType {
		return false
	}
	fi, ok := c.genericFunc(n.A)
	if !ok {
		c.notAType(n.A, obj)
		return true
	}
	f := c.info.Funcs[fi]
	c.report(diag.Diagnostic{
		Code:    diag.NotAType,
		Message: "`" + c.text(node) + "` is a function, not a type",
		Primary: diag.Label{Span: c.span(node), Text: "a type is expected here, and this is the function `" + f.Name + "` with its type arguments"},
		Related: []diag.Label{{Span: c.span(c.info.Objects[obj].Ident), Text: "`" + f.Name + "` is declared here, as a function"}},
		Notes:   []string{"type arguments after the name of a type make a type; after the name of a function they make a function, which is a value"},
		Help:    []string{"a variable takes the type of the function from its value, as in `f := " + c.text(node) + "`; written out, the type of a function starts with `func`"},
	})
	return true
}

// instanceOf checks a function with type parameters that is given type arguments, as
// in `Map[int, string]`: node is the name with its brackets, gfi the template, and args
// are the arguments. What comes of it is a function like any other, to be called or
// used as a value.
func (c *checker) instanceOf(node int32, gfi int32, args []int32) operand {
	n := c.tree.Node(node)
	called := toCall(c.usedAs(node))
	f := c.expr(n.A)
	g := c.info.Funcs[gfi].generic - 1
	given, ok := c.typeArgsOf(g, node, args)
	if f.mode != modeFunc || !ok {
		return invalid()
	}
	c.typeParams(g)
	d := c.gdecls[g]
	if d.state != resolved || len(given) > len(d.params) {
		// Too many arguments are reported when the arguments are checked.
		return invalid()
	}
	if len(given) < len(d.params) && called {
		// The call works out the rest from its arguments.
		c.partial[node] = given
		return operand{mode: modeFunc, typ: c.info.Funcs[gfi].Sig, obj: c.info.Funcs[gfi].Object}
	}
	if len(given) < len(d.params) {
		c.restNotInferred(node, gfi, len(given))
		return invalid()
	}
	c.resolve(c.info.Funcs[gfi].Object)
	if c.info.Funcs[gfi].Sig == types.Invalid || !c.sound(gfi) {
		// What is wrong with the signature was said at the declaration.
		return invalid()
	}
	inst := c.instFunc(gfi, given)
	c.info.Inst[node] = inst + 1
	if !c.info.Funcs[inst].Open {
		// What the declaration around the list depends on through the instance is
		// known when the instances are (see instances).
		c.use(c.info.Funcs[inst].Object)
	}
	if !called && !c.graphKnown(node, inst, false) {
		return invalid()
	}
	return operand{mode: modeFunc, typ: c.info.Funcs[inst].Sig, obj: c.info.Funcs[inst].Object}
}

// instKey is the key an instance is found by: the template, and the type arguments.
func instKey(gfi int32, targs []types.Type) string {
	var key strings.Builder
	key.WriteString(strconv.Itoa(int(gfi)))
	for _, t := range targs {
		key.WriteString("," + strconv.Itoa(int(t)))
	}
	return key.String()
}

// instName writes an instance as the program does: `Map[int, string]`.
func (c *checker) instName(name string, targs []types.Type) string {
	names := []string{}
	for _, t := range targs {
		names = append(names, c.info.Types.String(t))
	}
	return name + "[" + strings.Join(names, ", ") + "]"
}

// instFunc returns the instance of a template for a list of type arguments, one for
// each type parameter, and makes it when it is asked for the first time. The instance
// has parameters and results of its own, of the types that the type arguments make of
// those of the template, for the calls that are checked against it. What the body of
// the template was found to do is copied to it when every body has been checked.
func (c *checker) instFunc(gfi int32, targs []types.Type) int32 {
	T := &c.info.Types
	key := instKey(gfi, targs)
	if at, ok := c.insts[key]; ok {
		return at
	}
	c.needs(gfi)
	for _, t := range targs {
		c.needsMethods(t)
	}
	g := c.info.Funcs[gfi]
	from := c.gdecls[g.generic-1].params
	index := int32(len(c.info.Funcs))
	inst := g
	inst.generic, inst.TParams = 0, []types.Type{}
	inst.Of, inst.TArgs = gfi+1, targs
	inst.Name = c.instName(g.Name, targs)
	inst.Sig = T.Subst(g.Sig, from, targs)
	inst.Err = T.Subst(g.Err, from, targs)
	for _, t := range targs {
		inst.Open = inst.Open || T.Mentions(t)
	}
	shown := inst.Name
	if g.Method {
		// A method of an instance of its type: `List[int].Push`. The type arguments
		// that its name shows are those of its own type parameters.
		inst.RecvType = T.Subst(g.RecvType, from, targs)
		own := int(c.ownTypeParams(gfi))
		inst.Name = g.Name
		if own > 0 && own <= len(targs) {
			inst.Name = c.instName(g.Name, targs[len(targs)-own:])
		}
		shown = T.String(inst.RecvType) + "." + inst.Name
		if g.Recv != 0 {
			o := c.info.Objects[g.Recv]
			declared := o.Type
			o.Type, o.Func = inst.RecvType, index
			o.Whole = o.Whole || T.WholeFor(declared, o.Mode, o.Type)
			c.info.Objects = append(c.info.Objects, o)
			inst.Recv = int32(len(c.info.Objects) - 1)
		}
	}
	inst.Params, inst.Results = []int32{}, []int32{}
	for _, p := range g.Params {
		o := c.info.Objects[p]
		declared := o.Type
		o.Type, o.Func = T.Subst(declared, from, targs), index
		o.Whole = o.Whole || T.WholeFor(declared, o.Mode, o.Type)
		o.NoCall = declared != types.Invalid && T.ReadsFor(declared, o.Mode, o.Type)
		c.info.Objects = append(c.info.Objects, o)
		inst.Params = append(inst.Params, int32(len(c.info.Objects)-1))
	}
	for _, r := range g.Results {
		o := c.info.Objects[r]
		o.Type, o.Func = T.Subst(o.Type, from, targs), index
		c.info.Objects = append(c.info.Objects, o)
		inst.Results = append(inst.Results, int32(len(c.info.Objects)-1))
	}
	o := c.info.Objects[g.Object]
	o.Name, o.Type, o.Func, o.Used = shown, inst.Sig, index, true
	c.info.Objects = append(c.info.Objects, o)
	inst.Object = int32(len(c.info.Objects) - 1)
	c.info.Funcs = append(c.info.Funcs, inst)
	c.insts[key] = index
	return index
}

// typeParamNames lists the type parameters of a declaration as they would be written
// in brackets, `T, U`, and as a sentence names them, "`T` and `U`".
func (c *checker) typeParamNames(g int32) (string, string) {
	c.typeParams(g)
	names, quoted := []string{}, []string{}
	for _, p := range c.gdecls[g].params {
		names = append(names, c.info.Types.String(p))
		quoted = append(quoted, "`"+c.info.Types.String(p)+"`")
	}
	said := strings.Join(quoted, ", ")
	if k := len(quoted); k > 1 {
		said = strings.Join(quoted[:k-1], ", ") + " and " + quoted[k-1]
	}
	return strings.Join(names, ", "), said
}

// needsTypeArgs reports a function with type parameters that is used as a value
// without type arguments: it is no function until it has them, and only a call works
// them out.
func (c *checker) needsTypeArgs(node int32, fi int32) {
	f := c.info.Funcs[fi]
	list, said := c.typeParamNames(f.generic - 1)
	count := len(c.gdecls[f.generic-1].params)
	name := c.text(node)
	at := c.span(node)
	each := "a type for " + said
	if count > 1 {
		each = "a type for each of " + said
	}
	c.report(diag.Diagnostic{
		Code:    diag.GenericNotValue,
		Message: "`" + f.Name + "` is no value without its type arguments",
		Primary: diag.Label{Span: at, Text: "a function with type parameters, used as a value"},
		Related: []diag.Label{{Span: c.span(c.tree.Node(f.Decl).A), Text: "`" + f.Name + "` is declared with " + counted(count, "type parameter") + " here"}},
		Notes:   []string{"a function with type parameters stands for one function for each list of type arguments, so the value has to say which one it is; cb works the type arguments out only where the function is called, or where a function type that says them is expected of it, as for a parameter or a variable that is declared with its type"},
		Help:    []string{"write the type arguments in brackets: `" + name + "[" + list + "]`, with " + each},
	})
}

// restNotInferred reports a function with type parameters that is used as a value with
// a list of type arguments that is shorter than its list of type parameters. A call
// works the rest out from its arguments; a value has none to read.
func (c *checker) restNotInferred(node int32, fi int32, given int) {
	f := c.info.Funcs[fi]
	n := c.tree.Node(node)
	list, _ := c.typeParamNames(f.generic - 1)
	count := len(c.gdecls[f.generic-1].params)
	c.report(diag.Diagnostic{
		Code:    diag.GenericNotValue,
		Message: "`" + c.text(node) + "` is no value without the rest of its type arguments",
		Primary: diag.Label{Span: source.Span{Start: c.span(n.A).End, End: c.span(node).End}, Text: counted(given, "type argument") + " for " + counted(count, "type parameter")},
		Related: []diag.Label{{Span: c.span(c.tree.Node(f.Decl).A), Text: "`" + f.Name + "` is declared with " + counted(count, "type parameter") + " here"}},
		Notes:   []string{"a function with type parameters stands for one function for each list of type arguments, so the value has to say which one it is; the type arguments that a list leaves out are worked out only where the function is called, from the arguments of the call"},
		Help:    []string{"write a type argument for every type parameter: `" + c.text(n.A) + "[" + list + "]`"},
	})
}

// maxTypeDepth is how many types deep a type argument may be written, and types.MaxParts
// how many types it may be made of (see types.Beyond). A function with type parameters
// that asks for itself with a larger type argument each time, as
// `func F[T any](x T) { F[[]T](...) }` does, would ask without end; since a program
// declares a fixed number of such functions, asking without end must grow a type
// without end, and the limit stops all of it.
const maxTypeDepth = types.MaxDepth

// Root returns the function that a function literal is written in, through the
// literals around it: a negative number for one in the value of a package variable.
// For a function that is no literal it returns the function itself.
func (info Info) Root(fi int32) int32 {
	for fi >= 0 && info.Funcs[fi].Lit {
		fi = info.Funcs[fi].Outer
	}
	return fi
}

// Compiled reports whether code is made for an entry of Funcs: not for a signature
// without a body, not for a template nor a literal in one, and of the instances only
// for those that the program can reach.
//
// The entries that are made to follow a template on stand in types are compiled only
// into the program that is lowered for that, and the function literals of that program
// are those of the bodies it has.
func (info Info) Compiled(fi int32) bool {
	f := info.Funcs[fi]
	if f.Abstract || (f.StandIn != 0 && !f.Built && !info.Probe) {
		return false
	}
	if info.Probe && f.Lit {
		return f.StandIn == StandInBody
	}
	if f.Of != 0 {
		return f.Live
	}
	root := info.Root(fi)
	return root < 0 || !info.Funcs[root].Template()
}

// Bodied reports whether a function that is compiled has its body in the program that
// is lowered: every one has it in the program that is built, and only the instances
// for stand in types, with their function literals, in the one that is followed for
// them.
func (info Info) Bodied(fi int32) bool {
	return !info.LeftOut(fi) && (!info.Probe || info.Funcs[fi].StandIn == StandInBody)
}

// LeftOut reports whether the body of a function was not read: see Func.Unread. An instance is left out with
// the function that it is made of.
func (info Info) LeftOut(fi int32) bool {
	f := info.Funcs[fi]
	return f.Unread || f.Of != 0 && info.Funcs[f.Of-1].Unread
}

// StandIns reports whether the checker made instances for stand in types.
func (info Info) StandIns() bool {
	for _, f := range info.Funcs {
		if f.StandIn == StandInBody {
			return true
		}
	}
	return false
}

// InstKey is the key that an instance of a template is found by among the functions:
// see FuncsByKey.
func InstKey(template int32, targs []types.Type) string {
	return instKey(template, targs)
}

// Subst returns the type parameters and the type arguments that the types of an entry
// of Funcs are read under: those of the instance it is, or is a literal of, and two
// empty lists for any other.
func (info Info) Subst(fi int32) ([]types.Type, []types.Type) {
	if fi < 0 || info.Funcs[fi].Of == 0 {
		return []types.Type{}, []types.Type{}
	}
	root := info.Root(fi)
	return info.Funcs[info.Funcs[root].Of-1].TParams, info.Funcs[fi].TArgs
}

// live marks an instance as one that the program reaches, and adds it to the list of
// those whose bodies are still to be looked at.
func (c *checker) live(queue []int32, fi int32) []int32 {
	if c.info.Funcs[fi].Live || c.info.Funcs[fi].Open {
		return queue
	}
	c.info.Funcs[fi].Live = true
	queue = append(queue, fi)
	return queue
}

// instances finds, when every body has been checked, the instances that the program
// reaches, in the order of their first use: those that code outside the templates asks
// for, and then what each of them asks for in turn, with its type arguments in place
// of the type parameters of its template. Each gets what the body of its template was
// found to do, and an entry of its own for every function literal of that body.
func (c *checker) instances() {
	T := &c.info.Types
	owner := make([]int32, len(c.tree.Nodes))
	lits := map[int32][]int32{}
	declared := int32(len(c.info.Funcs))
	for fi := int32(0); fi < declared; fi++ {
		f := c.info.Funcs[fi]
		if f.Lit {
			if root := c.info.Root(fi); root >= 0 && c.info.Funcs[root].Template() {
				list := lits[root]
				list = append(list, fi)
				lits[root] = list
			}
			continue
		}
		if !f.Template() {
			continue
		}
		decl := c.tree.Node(f.Decl)
		stack := []int32{decl.B, decl.C}
		for at := 0; at < len(stack); at++ {
			if stack[at] == 0 {
				continue
			}
			owner[stack[at]] = fi + 1
			stack = append(stack, c.tree.Children(stack[at])...)
		}
	}
	asked := map[int32][]int32{}
	within := map[int32][]int32{}
	queue := []int32{}
	for node := int32(1); node < int32(len(owner)); node++ {
		if owner[node] != 0 {
			list := within[owner[node]-1]
			list = append(list, node)
			within[owner[node]-1] = list
		}
		at := c.info.Inst[node]
		if at == 0 {
			continue
		}
		if owner[node] == 0 {
			if !c.info.Funcs[at-1].Live {
				c.askedAt[at-1] = node
				c.info.Funcs[at-1].Asked = node
			}
			queue = c.live(queue, at-1)
			continue
		}
		list := asked[owner[node]-1]
		list = append(list, node)
		asked[owner[node]-1] = list
	}
	// The instances are followed depth first: what an instance asks for is made before
	// the next instance beside it. A template that asks for itself with a type that
	// grows then reaches the limit after as many steps as the limit counts, where
	// following them level by level would first make every instance of every level,
	// twice as many at each one when the template holds two such lists. The first
	// list that passes the limit ends the work: no instance is made after it.
	//
	//
	// The methods that the program reaches without naming them join the list as they
	// are found: by code outside the templates first, then by each instance.
	queue = c.takeWanted(queue, -1)
	// above[i] is the entry of the stack under queue[i], and top the one to take next.
	above := make([]int32, len(queue))
	top := int32(-1)
	for i := len(queue) - 1; i >= 0; i-- {
		above[i] = top
		top = int32(i)
	}
	endless := false
	c.deepSeen = false
	for top >= 0 && !endless {
		index := queue[top]
		top = above[top]
		found := len(queue)
		inst := c.info.Funcs[index]
		gfi := inst.Of - 1
		g := c.info.Funcs[gfi]
		from := c.gdecls[g.generic-1].params
		entry := map[int32]int32{gfi: index}
		for _, li := range lits[gfi] {
			lit := c.info.Funcs[li]
			lit.Of, lit.TArgs, lit.Live = li+1, inst.TArgs, true
			lit.Outer = entry[lit.Outer]
			c.info.Funcs = append(c.info.Funcs, lit)
			entry[li] = int32(len(c.info.Funcs) - 1)
		}
		c.depending(index)
		if c.deepSeen {
			// A method of a value that the body stores in an interface names a type
			// past the limit in its signature. It was reported; the instances that
			// follow would each store a deeper value, without end.
			endless = true
			break
		}
		for _, node := range asked[gfi] {
			target := c.info.Inst[node] - 1
			if e := c.info.Funcs[target]; e.Open {
				targs := []types.Type{}
				deep := false
				for _, t := range e.TArgs {
					t = T.Subst(t, from, inst.TArgs)
					targs = append(targs, t)
					deep = deep || T.Beyond(t)
				}
				if deep {
					// The types that the arguments are made of may have passed the
					// limit as well, which is the same mistake.
					c.tooDeep(node, index, e.Of-1, targs)
					_ = T.AllDeep()
					endless = true
					break
				}
				target = c.instFunc(e.Of-1, targs)
			}
			if !c.info.Funcs[target].Live {
				c.askedBy[target] = index
				c.askedAt[target] = node
				c.info.Funcs[target].Asked = node
			}
			c.uses[inst.Object] = added(c.uses[inst.Object], c.info.Funcs[target].Object)
			queue = c.live(queue, target)
		}
		if endless {
			break
		}
		c.formed(index, within[gfi])
		if c.tooDeepTypeIn(index) {
			break
		}
		queue = c.takeWanted(queue, index)
		for len(above) < len(queue) {
			above = append(above, -1)
		}
		for i := len(queue) - 1; i >= found; i-- {
			above[i] = top
			top = int32(i)
		}
	}
	for _, key := range c.notFormedAt {
		list := int32(key >> 32)
		c.enterFile(c.fileOf(list))
		c.from(list)
		c.report(c.notFormed[key])
	}
	c.enterFile(c.firstFile(c.goal))
	if endless || len(c.diags) > 0 {
		// A program that is not compiled: nothing follows its bodies.
		return
	}
	// The instances for stand in types come last: an instance that the program
	// reaches is compiled, and is none of them. Each is one body to follow. What it
	// asks for is given a signature and is not followed in turn: the body of every
	// template is followed for itself.
	for gfi := int32(0); gfi < declared; gfi++ {
		g := c.info.Funcs[gfi]
		if !g.Template() || g.Lit || g.dropped {
			continue
		}
		if c.onDemand(g.Pkg) {
			c.info.Funcs[gfi].Stood = true // the tests of cb follow it
			continue
		}
		from := c.gdecls[g.generic-1].params
		lists := c.standIns(gfi)
		stood := len(lists) > 0
		for _, list := range lists {
			index := c.instFunc(gfi, list)
			inst := c.info.Funcs[index]
			// A list may be one the program wrote itself, where a constraint lists
			// declared types: that instance is built as well.
			inst.Built = inst.Built || (inst.Live && inst.StandIn == 0)
			inst.Live, inst.StandIn = true, StandInBody
			c.info.Funcs[index] = inst
			c.depending(index)
			for _, node := range asked[gfi] {
				target := c.info.Inst[node] - 1
				if e := c.info.Funcs[target]; e.Open {
					targs := []types.Type{}
					for _, t := range e.TArgs {
						t = T.Subst(t, from, inst.TArgs)
						targs = append(targs, t)
						stood = stood && !T.Beyond(t)
					}
					if !stood {
						break
					}
					target = c.instFunc(e.Of-1, targs)
				}
				c.reachedByStandIn(target)
			}
			for _, node := range within[gfi] {
				if t := c.info.TypeOf[node]; stood && t != types.Invalid && T.Mentions(t) {
					T.Subst(t, from, inst.TArgs)
				}
			}
			for T.Deep() != types.Invalid {
				stood = false
				T.NextDeep()
			}
			if !stood {
				// A type that is too deep to make: the body is not followed with
				// this list, and the instances of the template are followed as
				// they are compiled.
				inst.Live, inst.StandIn = inst.Built, StandInReached
				c.info.Funcs[index] = inst
				break
			}
			// What the body asks for and the program does not reach: takeWanted
			// passes over every entry that is live already.
			for _, fi := range c.takeWanted([]int32{}, index) {
				c.info.Funcs[fi].StandIn = StandInReached
			}
			entry := map[int32]int32{gfi: index}
			for _, li := range lits[gfi] {
				lit := c.info.Funcs[li]
				lit.Of, lit.TArgs, lit.Live, lit.StandIn = li+1, inst.TArgs, true, StandInBody
				lit.Outer = entry[lit.Outer]
				c.info.Funcs = append(c.info.Funcs, lit)
				entry[li] = int32(len(c.info.Funcs) - 1)
			}
		}
		c.info.Funcs[gfi].Stood = stood
	}
}

// reachedByStandIn gives an entry that the body of a stand in instance names its place
// in the program that is followed, unless the program that is built reaches it too.
func (c *checker) reachedByStandIn(fi int32) {
	if f := c.info.Funcs[fi]; f.Of != 0 && !f.Live && !f.Open {
		f.Live, f.StandIn = true, StandInReached
		c.info.Funcs[fi] = f
	}
}

// takeWanted puts the instances of methods that the program reaches without naming
// them on the list of those to look at: by is the instance whose body asked for them,
// or -1 for code outside the templates.
func (c *checker) takeWanted(queue []int32, by int32) []int32 {
	c.wantCleanups()
	for i := 0; i < len(c.wantedInsts); i++ {
		fi := c.wantedInsts[i]
		f := c.info.Funcs[fi]
		if f.Live || f.Open {
			continue
		}
		if by >= 0 {
			c.askedBy[fi] = by
		}
		// Nothing wrote a list for it: what is said about it is said where its
		// type was first written, or else at its declaration.
		at := c.typeAt[f.RecvType]
		if at == 0 {
			at = c.tree.Node(c.info.Funcs[f.Of-1].Decl).A
		}
		c.askedAt[fi] = at
		c.info.Funcs[fi].Asked = at
		queue = c.live(queue, fi)
	}
	c.wantedInsts = []int32{}
	return queue
}

// askedRoot returns where the program asked for the first instance of the chain that
// led to an instance.
func (c *checker) askedRoot(index int32) int32 {
	root := index
	for {
		by, asked := c.askedBy[root]
		if !asked {
			break
		}
		root = by
	}
	return c.askedAt[root]
}

// unformed says what is wrong with a type that type arguments made: nothing, a result
// type whose value and error cannot be told apart, or a type whose values take more
// room than a value may.
type unformed struct {
	kind uint8 // 0 for a type that is good
	typ  types.Type
}

// The ways a type that type arguments made can be no type of the language.
const (
	formedWell uint8 = iota
	formedIndistinct
	formedTooLarge
	formedTwice
)

// malformed looks, in a type that type arguments made, for a part that is no type of
// the language: what is checked where a type is written is checked here for a type
// that nobody wrote.
func (c *checker) malformed(t types.Type, depth int) unformed {
	T := &c.info.Types
	if t == types.Invalid || depth > maxTypeDepth+8 {
		return unformed{}
	}
	if bad, known := c.formedAs[t]; known {
		return bad
	}
	c.formedAs[t] = unformed{}
	parts := []types.Type{}
	bad := unformed{}
	switch T.Kind(t) {
	case types.KindArray, types.KindSlice, types.KindPointer, types.KindShared, types.KindOptional, types.KindRaw, types.KindChan:
		parts = append(parts, T.Elem(t))
	case types.KindMap:
		parts = append(parts, T.Key(t), T.Elem(t))
	case types.KindResult:
		parts = append(parts, T.Value(t), T.Err(t))
		if c.mixed(t) {
			bad = unformed{kind: formedIndistinct, typ: t}
		}
	case types.KindTuple:
		for i := 0; i < T.Count(t); i++ {
			parts = append(parts, T.At(t, i))
		}
	case types.KindFunc:
		for i := 0; i < T.Count(t); i++ {
			parts = append(parts, T.At(t, i))
		}
		parts = append(parts, T.Results(t))
	case types.KindStruct:
		for i := 0; i < T.NumFields(t); i++ {
			parts = append(parts, T.Field(t, i).Type)
		}
	case types.KindInterface:
		for i := 0; i < T.NumMembers(t); i++ {
			parts = append(parts, T.Member(t, i))
		}
		for i := 0; i < T.NumIMethods(t); i++ {
			parts = append(parts, T.IMethod(t, i).Sig)
		}
		if _, twice := c.memberTwice(t); twice {
			bad = unformed{kind: formedTwice, typ: t}
		}
	case types.KindNamed:
		// An instance of a type: what the type arguments make of its declaration.
		if T.Origin(t) != types.Invalid && !T.IsGeneric(t) && T.Expanded(t) {
			parts = append(parts, T.Underlying(t))
		}
	}
	for _, part := range parts {
		if bad.kind != formedWell {
			break
		}
		bad = c.malformed(part, depth+1)
	}
	if origin := T.Origin(t); bad.kind != formedWell && T.Kind(t) == types.KindNamed && origin != types.Invalid && !T.IsGeneric(t) {
		if c.saidThere(T.Underlying(origin), T.TypeArgs(origin), T.TypeArgs(t), bad, depth+1) {
			bad = unformed{}
		}
	}
	if bad.kind == formedTwice && T.Kind(t) == types.KindNamed && bad.typ == T.Underlying(t) {
		// The union has a name: the instance is the type that lists a member twice.
		bad.typ = t
	}
	if bad.kind == formedWell && T.Kind(t) != types.KindTuple && T.Kind(t) != types.KindFunc {
		if large, own := T.TooLarge(t, c.on.Layout); large && own {
			bad = unformed{kind: formedTooLarge, typ: t}
		}
	}
	c.formedAs[t] = bad
	return bad
}

// mixed reports whether the value and the error of a result type cannot be told apart.
func (c *checker) mixed(t types.Type) bool {
	T := &c.info.Types
	if T.Kind(t) != types.KindResult || T.Kind(T.Value(t)) == types.KindTuple {
		return false
	}
	value, err := T.Value(t), T.Err(t)
	return c.way(typed(value), err).state != wayNone || c.way(typed(err), value).state != wayNone
}

// memberTwice returns a member that a closed union lists twice, which type arguments
// can make of two members that are written differently.
func (c *checker) memberTwice(t types.Type) (types.Type, bool) {
	T := &c.info.Types
	if !T.IsUnion(t) {
		return types.Invalid, false
	}
	for i := 0; i < T.NumMembers(t); i++ {
		for k := 0; k < i; k++ {
			if T.Member(t, k) == T.Member(t, i) {
				return T.Member(t, i), true
			}
		}
	}
	return types.Invalid, false
}

// saidThere reports whether what is wrong with an instance was reported where its type
// is declared: declared is that type, with the type parameters in params, and it is no
// type of the language for the same reason, whatever the type arguments are.
func (c *checker) saidThere(declared types.Type, params []types.Type, given []types.Type, bad unformed, depth int) bool {
	own := c.malformed(declared, depth)
	return own.kind == bad.kind && c.info.Types.Subst(own.typ, params, given) == bad.typ
}

// notFormedText fills in what a message on a type that is no type says of it: needs is
// how the message begins, as in "`f[int]` needs".
func (c *checker) notFormedText(d *diag.Diagnostic, bad unformed, needs string) {
	T := &c.info.Types
	switch bad.kind {
	case formedIndistinct:
		value, err := T.Value(bad.typ), T.Err(bad.typ)
		d.Message = needs + " the type `" + c.inResult(value) + " ! " + c.inResult(err) + "`, whose value and error cannot be told apart"
		d.Primary.Text = "these type arguments make the type `" + c.inResult(value) + " ! " + c.inResult(err) + "`"
		d.Notes = []string{"where a `T ! E` is expected, a `T` is the value and an `E` is the error, with no keyword to say which; so neither type may be assignable to the other"}
		d.Help = []string{"use a type argument that no error can be stored in and that cannot be stored as one: a struct that holds the value, for one"}
	case formedTooLarge:
		d.Message = needs + " the type `" + c.typeName(bad.typ) + "`, whose values are too large"
		d.Notes = []string{"a value of type `" + c.typeName(bad.typ) + "` would take more than " + strconv.FormatInt(c.on.Layout.Max, 10) + " bytes, the most a value may take"}
		d.Help = []string{"what is that large belongs in a slice, which gets its room when the program runs"}
	case formedTwice:
		member, _ := c.memberTwice(bad.typ)
		d.Message = needs + " the union `" + c.typeName(bad.typ) + "`, which lists `" + c.typeName(member) + "` twice"
		d.Primary.Text = "these type arguments make two members of the union one type, `" + c.typeName(member) + "`"
		d.Notes = []string{"the members of a union are different types, each listed once: the value says which of them it holds, and a `switch` on it has one case for each"}
		d.Help = []string{"use type arguments that make every member of the union a type of its own"}
	}
}

// writtenInstances checks every instance of a type that the program wrote: what the type
// arguments make of the declaration, and of every type that it holds, must be types of the
// language. What is checked for a function with type parameters where it is asked for (see
// formed) is checked here for a type, and reported where the program first wrote the
// instance. That may be in a declaration with type parameters of its own, as `Out[T, T]`
// is in `type Log[T any] struct { first Out[T, T] }`: what is wrong there whatever T is, is
// told there and not for an instance of that (see saidThere).
func (c *checker) writtenInstances() {
	T := &c.info.Types
	said := map[types.Type]bool{}
	c.writtenAliases(said)
	for i := 0; i < T.NumInstances(); i++ {
		t := T.InstanceAt(i)
		node, written := c.typeAt[t]
		if !written || !T.Expanded(t) {
			continue
		}
		bad := c.malformed(t, 0)
		if bad.kind == formedWell || said[bad.typ] || c.wrongArg(T.TypeArgs(t)) {
			continue
		}
		c.enterFile(c.fileOf(node))
		c.from(node)
		d := diag.Diagnostic{
			Code:    diag.TypeNotFormed,
			Message: "`" + c.typeName(t) + "` needs the type `" + c.typeName(bad.typ) + "`, which is no type",
			Primary: diag.Label{Span: c.span(node), Text: "these type arguments make the type `" + c.typeName(bad.typ) + "`"},
		}
		c.notFormedText(&d, bad, "`"+c.typeName(t)+"` needs")
		if bad.typ == t {
			d.Message = strings.Replace(d.Message, "needs the union `"+c.typeName(t)+"`, which lists", "lists", 1)
		}
		origin := T.Origin(t)
		names := []string{}
		for k, p := range T.TypeArgs(origin) {
			names = append(names, "`"+T.String(p)+"` is `"+c.typeName(T.TypeArgs(t)[k])+"`")
		}
		d.Notes = append(d.Notes, "an instance of a type is made of what the type is declared as, with the type arguments in place: in `"+c.typeName(t)+"` "+strings.Join(names, ", "))
		c.report(d)
	}
	c.enterFile(c.firstFile(c.goal))
}

// wrongArg reports whether one of the type arguments that the program wrote is no type of
// the language itself, which is told where the argument is written.
func (c *checker) wrongArg(given []types.Type) bool {
	for _, arg := range given {
		if c.malformed(arg, 0).kind != formedWell {
			return true
		}
	}
	return false
}

// formed checks that the type arguments of an instance make, of every type that its
// template writes or uses, a type the language has: nodes are the nodes of the
// template. It is the one thing that an instance can be reported for, and it is
// reported where the type arguments were written. A type that is none whatever the type
// arguments are, as an `Out[T, T]` of the template, is told where the template writes it,
// and for no instance (see saidThere).
func (c *checker) formed(index int32, nodes []int32) {
	T := &c.info.Types
	inst := c.info.Funcs[index]
	g := c.info.Funcs[inst.Of-1]
	from := c.gdecls[g.generic-1].params
	wrong := func(t types.Type, made types.Type) unformed {
		bad := c.malformed(made, 0)
		if bad.kind != formedWell && c.saidThere(t, from, inst.TArgs, bad, 0) {
			return unformed{}
		}
		return bad
	}
	bad, at, declared := wrong(g.Sig, inst.Sig), int32(0), types.Invalid
	if bad.kind != formedWell {
		at, declared = c.tree.Node(g.Decl).B, g.Sig
	}
	for _, node := range nodes {
		if bad.kind != formedWell {
			break
		}
		t := c.info.TypeOf[node]
		if t == types.Invalid || !T.Mentions(t) {
			continue
		}
		if bad = wrong(t, T.Subst(t, from, inst.TArgs)); bad.kind != formedWell {
			at, declared = node, t
		}
	}
	if bad.kind == formedWell {
		return
	}
	// The list that the program wrote: the one that asked for the first instance of
	// the chain that led here.
	chain := []int32{}
	root := index
	for {
		chain = append(chain, root)
		by, asked := c.askedBy[root]
		if !asked {
			break
		}
		root = by
	}
	list := c.askedAt[root]
	c.enterFile(c.fileOf(list))
	c.from(list)
	d := diag.Diagnostic{
		Code:    diag.TypeNotFormed,
		Message: "`" + inst.Name + "` needs the type `" + c.typeName(bad.typ) + "`, which is no type",
		Primary: diag.Label{Span: c.span(list), Text: "these type arguments make the type `" + c.typeName(bad.typ) + "`"},
	}
	c.notFormedText(&d, bad, "`"+inst.Name+"` needs")
	if len(chain) > 1 {
		steps := []string{}
		for i := len(chain) - 1; i >= 0 && len(steps) < 5; i-- {
			steps = append(steps, "`"+c.info.Funcs[chain[i]].Name+"`")
		}
		d.Notes = append(d.Notes, "the type arguments reach `"+g.Name+"` through "+strings.Join(steps, ", which asks for "))
	}
	c.enterFile(g.File)
	written := "`" + c.typeName(declared) + "`"
	if declared == g.Sig {
		written = "the signature of `" + g.Name + "`"
	}
	names := []string{}
	for i, p := range from {
		names = append(names, "`"+T.String(p)+"` is `"+c.typeName(inst.TArgs[i])+"`")
	}
	d.Related = []diag.Label{{Span: c.span(at), Text: written + " is written here, and in `" + inst.Name + "` " + strings.Join(names, ", ")}}
	// One list may reach the type through several instances, each of which asks for
	// the next: the last of them is where the type is written, and is the one shown.
	key := int64(list)<<32 | int64(bad.typ)
	if _, found := c.notFormed[key]; !found {
		c.notFormedAt = append(c.notFormedAt, key)
	}
	c.notFormed[key] = d
}

// added returns a list of objects with one more in it, unless it is there.
func added(list []int32, obj int32) []int32 {
	for _, have := range list {
		if have == obj {
			return list
		}
	}
	list = append(list, obj)
	return list
}

// depending records what an instance depends on, for the order of initialization: all
// that its template does, the methods that its constraints list, as the type
// arguments have them, and for each type that the template names or stores in an
// interface with a type parameter in it, the type that the type arguments make of it.
// A declaration that asks for the instance depends on all of it.
func (c *checker) depending(index int32) {
	T := &c.info.Types
	inst := c.info.Funcs[index]
	g := c.info.Funcs[inst.Of-1]
	from := c.gdecls[g.generic-1].params
	c.uses[inst.Object] = added(c.uses[inst.Object], g.Object)
	for _, call := range c.paramCalls {
		if call.from == g.Object {
			c.callsOn(inst.Object, T.Subst(call.iface, from, inst.TArgs), call.name, call.pkg, false)
		}
	}
	known := len(c.uses[inst.Object])
	for i, p := range from {
		constraint, arg := T.ParamConstraint(p), inst.TArgs[i]
		if constraint == types.Invalid {
			continue
		}
		constraint = T.Subst(constraint, from, inst.TArgs)
		for m := 0; m < T.NumIMethods(constraint); m++ {
			asked := T.IMethod(constraint, m)
			c.callsOn(inst.Object, arg, asked.Name, asked.Pkg, true)
		}
	}
	for _, may := range c.uses[inst.Object][known:] {
		c.boundUse[edge{from: inst.Object, to: may}] = true
	}
	saved := c.depends
	c.depends = inst.Object
	count := len(c.typeUses)
	for i := 0; i < count; i++ {
		if use := c.typeUses[i]; use.from == g.Object && T.Mentions(use.typ) {
			c.names(T.Subst(use.typ, from, inst.TArgs))
		}
	}
	c.depends = saved
	for _, kept := range c.paramStored {
		if kept.from == g.Object {
			// The type is made here, and its methods are asked for after. Those of
			// a type past the limit are not: the type is the body's, and the pass
			// over the instances reports it where it stands, by the call that grows
			// or by the body, and not as the signature of one of the methods.
			held := T.Subst(kept.typ, from, inst.TArgs)
			if T.Deep() != types.Invalid {
				return
			}
			c.following = index + 1
			c.stores(held)
			c.following = 0
		}
	}
	for _, kept := range c.paramAsks {
		if kept.from != g.Object {
			continue
		}
		holder, asked := T.Subst(kept.holder, from, inst.TArgs), T.Subst(kept.asked, from, inst.TArgs)
		if T.Deep() != types.Invalid {
			return
		}
		c.following = index + 1
		if T.IsUnion(holder) {
			c.foundAs(holder, asked)
		} else {
			c.looksFor(holder, asked)
		}
		c.following = 0
	}
}

// callsOn records that an instance calls a method on a value of a type that its type arguments
// made, and asks for the method where the type has one. bound is set for a call that only the
// constraint of a type parameter suggests.
func (c *checker) callsOn(from int32, t types.Type, name string, pkg int32, bound bool) {
	T := &c.info.Types
	if T.IsDynamic(t) {
		// Which methods a call through the interface reaches is known when the whole program is
		// checked.
		c.dynamicCalls = append(c.dynamicCalls, dynamicCall{from: from, iface: t, name: name, pkg: pkg, bound: bound})
		return
	}
	if sel := T.MethodOf(t, name, pkg); sel.Promoted() {
		c.throughPromoted(from, sel, bound)
	} else if sel.Kind == types.MethodSel {
		c.uses[from] = added(c.uses[from], c.info.Funcs[sel.Method.Func].Object)
		c.want(sel)
	}
	// A union that lists the method: the call goes to the method of the member the value holds, so
	// the instance depends on each of them.
	for i := 0; i < T.NumMembers(t); i++ {
		if own := T.LookupFrom(T.Member(t, i), name, pkg); own.Promoted() {
			c.throughPromoted(from, own, bound)
		} else if own.Kind == types.MethodSel {
			c.uses[from] = added(c.uses[from], c.info.Funcs[own.Method.Func].Object)
			c.want(own)
		}
	}
}

// settle gives an instance that the program reaches, or the entry that such an
// instance has for a function literal of its template, what the checker found about
// the body it shares with the template. It runs when the last pass has looked at the
// bodies.
func (c *checker) settle(index int32) {
	T := &c.info.Types
	own := c.info.Funcs[index]
	made := c.info.Funcs[own.Of-1]
	made.Of, made.TArgs, made.Live, made.Asked = own.Of, own.TArgs, true, own.Asked
	made.StandIn, made.Built, made.Stood = own.StandIn, own.Built, false
	if own.Lit {
		from, to := c.info.Subst(index)
		made.Outer = own.Outer
		made.Sig, made.Err = T.Subst(made.Sig, from, to), T.Subst(made.Err, from, to)
		captures := []Capture{}
		for _, held := range made.Captures {
			held.Type = T.Subst(held.Type, from, to)
			captures = append(captures, held)
		}
		made.Captures = captures
		c.info.Funcs[index] = made
		return
	}
	g := made
	made.generic, made.TParams = 0, []types.Type{}
	made.Name, made.Sig, made.Err, made.Object = own.Name, own.Sig, own.Err, own.Object
	made.Params, made.Results = own.Params, own.Results
	made.Recv, made.RecvType = own.Recv, own.RecvType
	c.info.Funcs[index] = made
	if g.Recv != 0 && own.Recv != 0 {
		c.refresh(g.Recv, own.Recv)
	}
	for i, p := range g.Params {
		c.refresh(p, own.Params[i])
	}
	for i, r := range g.Results {
		c.refresh(r, own.Results[i])
	}
}

// settleInstances settles every instance that the program reaches: see settle.
func (c *checker) settleInstances() {
	for fi := range c.info.Funcs {
		if f := c.info.Funcs[fi]; f.Of != 0 && f.Live {
			c.settle(int32(fi))
		}
	}
}

// refresh gives a parameter or a result of an instance what the body of the template
// was found to do with its own: the instance keeps its type, and what follows from it.
func (c *checker) refresh(from int32, to int32) {
	o, own := c.info.Objects[from], c.info.Objects[to]
	o.Type, o.Func, o.Whole, o.NoCall = own.Type, own.Func, own.Whole, own.NoCall
	c.info.Objects[to] = o
}

// tooDeep reports a type argument that passes the limit (see types.Beyond):
// node is the list that asks for it, inside the instance by, and of is the template
// that is asked for with the type arguments targs.
func (c *checker) tooDeep(node int32, by int32, of int32, targs []types.Type) {
	T := &c.info.Types
	c.enterFile(c.info.Funcs[by].File)
	c.from(node)
	// The chain of instances that led here, the first ones first.
	chain := []int32{}
	for at := by; ; at = c.askedBy[at] {
		chain = append(chain, at)
		if _, asked := c.askedBy[at]; !asked {
			break
		}
	}
	steps := []string{}
	for i := len(chain) - 1; i >= 0 && len(steps) < 4; i-- {
		// The name of the object says the instance of the type for a method.
		steps = append(steps, "`"+c.info.Objects[c.info.Funcs[chain[i]].Object].Name+"`")
	}
	deepest := targs[0]
	for _, t := range targs {
		if T.Beyond(t) && !T.Beyond(deepest) || T.Depth(t) > T.Depth(deepest) {
			deepest = t
		}
	}
	shown := T.String(deepest)
	if len(shown) > 60 {
		shown = shown[:28] + " ... " + shown[len(shown)-28:]
	}
	g := c.info.Funcs[of]
	name, why, help := g.Name, "cb makes one function for each list of type arguments, so a function that asks for itself with a type that grows each time would need functions without end", "call `"+g.Name+"` with a type argument that does not grow from one call to the next"
	if g.Method {
		// The type arguments of a method are those of its type, and then its own.
		name = c.info.Objects[g.Object].Name
		why = "cb makes one method for each instance of its type, and for each list of type arguments of its own, so a method that asks for itself on a type that grows each time would need methods without end"
		help = "call `" + g.Name + "` on a value of a type that does not grow from one call to the next, and with type arguments of its own that do not grow either"
	}
	notes := []string{"the instances start with " + strings.Join(steps, ", then ") + ", and go on without end"}
	if T.Depth(deepest) > types.MaxDepth {
		// One that doubles at every step is too large to be shown.
		notes = append(notes, "the type argument that passed the limit is `"+shown+"`")
	}
	notes = append(notes, why)
	c.report(diag.Diagnostic{
		Code:    diag.TypeTooDeep,
		Message: "`" + name + "` is asked for with a type argument that is " + c.beyond(deepest),
		Primary: diag.Label{Span: c.span(node), Text: "each instance asks for another one here, with a larger type argument"},
		Notes:   notes,
		Help:    []string{help},
	})
}
