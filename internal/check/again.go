package check

import (
	"github.com/comeback-lang/comeback/internal/diag"
	"github.com/comeback-lang/comeback/internal/types"
)

// This file sees to it that what a declaration is read as does not depend on where it
// stands among the others.
//
// Most of what a declaration names is a type that need not be known: its name is enough. An
// interface is different. One that embeds another has the methods and the terms of that
// one, copied into it, and which types a list of terms admits depends on what these are
// declared as. Where the other is an instance, `Seq[Item]`, what is copied is what the
// instance is made of, and that may not be final yet: `Item` may be declared later, and
// what a function in it says of its parameters rests on what other types hold (see expand
// in the table of types).
//
// A declaration that was read so is a draft. Which kind of type it declares is known, also
// whether an interface lists types, and that is all that anyone else is told of it for
// good. What would be said of its lines is withheld. Once every declaration was read the
// drafts are read again, each from what is final by then, until none is left. A reading
// that makes a declaration final makes the instances final that asked about it, and these
// the next declarations. Each turn makes something final that never changes after, so the
// order in which that is done has no say in the outcome, and the turns end.

// onLines reports whether a message with this code is about the lines of an interface or
// the terms of a list: it then rests on what these are made of.
func onLines(code string) bool {
	return code == diag.BadInterface || code == diag.BadUnionMember || code == diag.BadConstraint
}

// inDoubt notes that the declaration which is being read holds something that is not final.
// Where every type is known, and no list is being read, nothing is left to wait for.
func (c *checker) inDoubt() {
	if !c.lastReading && (!c.typesDone || c.inList > 0 || c.unsettled > 0) {
		c.doubt = true
	}
}

// answered ends a question on the terms of a list that began with Ask.
func (c *checker) answered() {
	if !c.info.Types.Answered() {
		c.inDoubt()
	}
}

// interfaceAs returns the interface that a declared interface or an instance of one is made
// of, for a declaration that takes its methods or its terms.
func (c *checker) interfaceAs(t types.Type) types.Type {
	T := &c.info.Types
	if T.Kind(t) != types.KindNamed {
		return t
	}
	if !T.Final(t) {
		c.inDoubt()
	}
	if u := T.Shape(t); u != types.Invalid {
		return u
	}
	return t
}

// shape returns the underlying type of t, also where it is not known yet because an instance
// waits for its type arguments: what the declaration of the instance makes of them, or what
// that writes itself. Which kind of type t is does not depend on more. Invalid is returned
// for a type whose own declaration is being read.
func (c *checker) shape(t types.Type) types.Type {
	T := &c.info.Types
	seen := map[types.Type]bool{}
	for T.Kind(t) == types.KindNamed && T.Shape(t) == types.Invalid && !seen[t] {
		seen[t] = true
		over := T.Origin(t)
		if over == types.Invalid || over == t {
			over = c.declaredOver[c.info.Ref[c.tree.Node(T.Decl(t)).A]]
		}
		t = over
	}
	return T.Shape(t)
}

// draft notes a declared type that was read as a draft: under is what it was read as, or
// Invalid where that could not be said yet.
func (c *checker) draft(obj int32, under types.Type) {
	T := &c.info.Types
	o := c.info.Objects[obj]
	spec := c.tree.Node(o.spec)
	c.drafts = append(c.drafts, obj)
	c.isDraft[obj] = true
	switch {
	case c.isAlias(obj):
		o.Type = under
	case under != types.Invalid:
		T.SetOfC(o.Type, T.OfC(under))
		T.SetDraft(o.Type, under)
		c.declaredOver[obj] = under
	}
	o.state = resolved
	c.info.Objects[obj] = o
	c.info.TypeOf[spec.A] = o.Type
}

// readAgain reads the drafts until none is left. Where a turn makes nothing known, what is
// left waits for an instance that was held back, or for itself. The declarations that ask
// for instances without end are refused then, after which the others are made, and what
// waits for itself is ended by the table (see Settle there).
func (c *checker) readAgain() {
	T := &c.info.Types
	c.rereading = true
	for len(c.drafts)+len(c.draftLists) > 0 {
		objs, lists, open, blank := c.drafts, c.draftLists, T.Open(), c.blankDrafts()
		c.drafts, c.draftLists = []int32{}, []int32{}
		// What an alias stood for may have been made with a draft.
		c.aliasRead = map[string]types.Type{}
		for _, obj := range objs {
			c.isDraft[obj] = false
			c.info.Objects[obj].state = unresolved
			c.forget(c.tree.Node(c.info.Objects[obj].spec).B)
		}
		for _, g := range lists {
			c.gdecls[g].state = unresolved
			for i := 0; i < c.tree.ListLen(c.gdecls[g].list); i++ {
				c.forget(c.tree.ListAt(c.gdecls[g].list, i))
			}
		}
		for _, obj := range objs {
			switch {
			case c.info.Objects[obj].state != unresolved:
			case c.unsettled > 0:
				// A type that a function declares is read where it stands.
				c.resolveType(obj)
			default:
				c.resolve(obj)
			}
		}
		for _, g := range lists {
			c.typeParams(g)
		}
		if len(c.drafts)+len(c.draftLists) >= len(objs)+len(lists) && T.Open() >= open && c.blankDrafts() >= blank && !c.tellEndless() && !T.Settle() {
			c.lastReading = true
		}
	}
	c.rereading, c.lastReading = false, false
	if c.refusedOne {
		c.refuseUsers()
	}
}

// blankDrafts returns how many of the drafts are of a type of which nothing is known yet, not
// even which kind of type it is. A turn that makes them fewer has made something known,
// also where each of them is a draft as before.
func (c *checker) blankDrafts() int {
	T, n := &c.info.Types, 0
	for _, obj := range c.drafts {
		if t := c.info.Objects[obj].Type; t == types.Invalid || T.Underlying(t) == types.Invalid {
			n++
		}
	}
	return n
}

// refuseUsers refuses what is declared with a type that was refused: a type that names it,
// and the constraint of a type parameter that does. That is what becomes of those that are
// read after the refused type, and the order is to have no say in it. The message on the
// refused type says what is wrong, and nothing is said of the others.
func (c *checker) refuseUsers() {
	T := &c.info.Types
	for c.refusedOne {
		c.refusedOne = false
		for obj := range c.info.Objects {
			o := c.info.Objects[obj]
			if o.Kind != ObjType || o.spec == 0 || o.Type == types.Invalid {
				continue
			}
			if spec := c.tree.Node(o.spec); c.namesRefused(spec.B) {
				c.info.Objects[obj].Type, c.info.TypeOf[spec.A], c.refusedOne = types.Invalid, types.Invalid, true
			}
		}
	}
	for _, d := range c.gdecls {
		at := c.lead(d)
		for i := 0; d.list != 0 && at < len(d.params) && i < c.tree.ListLen(d.list); i++ {
			e := c.tree.Node(c.tree.ListAt(d.list, i))
			refused := c.namesRefused(e.B)
			for k := 0; k < c.tree.ListLen(e.A); k++ {
				if refused && T.ParamConstraint(d.params[at]) != types.Invalid {
					T.SetConstraint(d.params[at], types.Invalid)
				}
				at++
			}
		}
	}
}

// namesRefused reports whether the type that is written at node names one that was refused.
func (c *checker) namesRefused(node int32) bool {
	for n := c.firstNode(node); n <= node; n++ {
		if obj := c.info.Ref[n]; obj != 0 && c.info.Objects[obj].Kind == ObjType && c.info.Objects[obj].Type == types.Invalid {
			return true
		}
	}
	return false
}

// firstNode returns the first of the nodes that a node is made of. A node follows those that
// it is made of, and these follow each other as they are written.
func (c *checker) firstNode(node int32) int32 {
	start := c.span(node).Start
	for node > 1 && c.span(node-1).Start >= start {
		node--
	}
	return node
}

// forget takes back what waits to be checked for the nodes that last is made of, which are
// read again: the reading notes it anew.
func (c *checker) forget(last int32) {
	first := c.firstNode(last)
	in := func(node int32) bool {
		return first <= node && node <= last
	}
	args, uses, keys, results, unions, pairs, views := []argCheck{}, []valueUse{}, []keyLater{}, []resultLater{}, []int32{}, []resultPair{}, []viewLater{}
	for _, a := range c.argsLater {
		if !in(a.node) {
			args = append(args, a)
		}
	}
	for _, u := range c.valueUses {
		if !in(u.node) {
			uses = append(uses, u)
		}
	}
	for _, k := range c.keysWait {
		if !in(k.node) {
			keys = append(keys, k)
		}
	}
	for _, r := range c.resultsWait {
		if !in(r.errNode) {
			results = append(results, r)
		}
	}
	for _, node := range c.unions {
		if !in(node) {
			unions = append(unions, node)
		}
	}
	for _, r := range c.pairs {
		if !in(r.errNode) {
			pairs = append(pairs, r)
		}
	}
	for _, v := range c.viewsWait {
		if !in(v.node) {
			views = append(views, v)
		}
	}
	c.argsLater, c.valueUses, c.keysWait, c.resultsWait, c.unions, c.pairs, c.viewsWait = args, uses, keys, results, unions, pairs, views
}

// tellWithheld gives the messages that were withheld where a type is none and no message
// says why: a declaration never becomes invalid in silence.
func (c *checker) tellWithheld() {
	if len(c.diags) > 0 || len(c.withheld) == 0 {
		return
	}
	for _, o := range c.info.Objects {
		if o.Kind == ObjType && o.Ident != 0 && o.Type == types.Invalid {
			c.diags = append(c.diags, c.withheld...)
			return
		}
	}
}
