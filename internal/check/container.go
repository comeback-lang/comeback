package check

import (
	"strings"

	"github.com/comeback-lang/comeback/internal/syntax"
	"github.com/comeback-lang/comeback/internal/types"
)

// This file finds the methods with which a declared container does what the language does
// itself for a slice or a map: an `arena.Arena` is not indexed, it has `Get` and `At`. The
// messages on `len(nodes)`, `nodes[h]`, `delete(nodes, h)` and `range nodes` name them.

// methodsLike returns the names of the methods of t that the program may call and whose
// signature is as asked, in the order in which they are declared.
func (c *checker) methodsLike(t types.Type, asked func(sel types.Selection, sig types.Type) bool) []string {
	T := &c.info.Types
	names := []string{}
	if T.Under(t) == types.KindPointer {
		t = T.Elem(T.Underlying(t)) // a method is called through a pointer as it stands
	}
	if t == types.Invalid || T.Kind(t) != types.KindNamed {
		return names
	}
	for _, name := range T.Names(t, c.at) {
		sel := T.LookupFrom(t, name, c.at)
		if sel.Kind != types.MethodSel || sel.Method.Func < 0 || sel.Method.Unsafe || sel.Method.Own > 0 {
			continue
		}
		if sig := c.methodSig(sel); sig != types.Invalid && asked(sel, sig) {
			names = append(names, name)
		}
	}
	return names
}

// comesWithCb reports whether a type is declared by a package that comes with cb: what its
// methods do is known, and a message may say it. Of a method that the program declares only
// the signature is known.
func (c *checker) comesWithCb(t types.Type) bool {
	T := &c.info.Types
	if T.Under(t) == types.KindPointer {
		t = T.Elem(T.Underlying(t))
	}
	pkg := T.Package(t)
	return pkg >= 0 && c.info.Packages[pkg].Held
}

// receiverText returns the text of a value as it stands in front of `.Method()`. A pointer
// is followed by the call itself, so `*p` becomes `p`.
func (c *checker) receiverText(node int32) string {
	n := c.tree.Node(node)
	switch {
	case n.Kind == syntax.NodeUnary && n.Op == syntax.Mul && c.info.Types.Under(c.info.TypeOf[c.strip(n.A)]) == types.KindPointer:
		return c.receiverText(n.A)
	case n.Kind == syntax.NodeUnary, n.Kind == syntax.NodeBinary, n.Kind == syntax.NodeOr:
		return "(" + c.text(node) + ")"
	}
	return c.text(node)
}

// countHelp names the method that counts what a value of type t holds, for a value without
// a length that is written at node.
func (c *checker) countHelp(t types.Type, node int32) []string {
	T := &c.info.Types
	for _, name := range c.methodsLike(t, func(sel types.Selection, sig types.Type) bool {
		return sel.Method.Mode == types.ModeDefault && T.Count(sig) == 0 && T.Count(T.Results(sig)) == 1 && T.At(T.Results(sig), 0) == types.Int
	}) {
		if name == "Len" {
			return []string{"`" + c.receiverText(node) + ".Len()` is the number of values that it holds"}
		}
	}
	return []string{}
}

// takesKey reports whether a method of the signature sig has one parameter, which the key by
// can be passed for.
func (c *checker) takesKey(sig types.Type, by operand) bool {
	T := &c.info.Types
	if T.Count(sig) != 1 || by.mode == modeInvalid {
		return false
	}
	key := T.At(sig, 0)
	return by.typ == key || T.IsUntyped(by.typ) && c.way(by, key).state == wayFound
}

// lookupHelp names the methods that look a value up in one of type t, which is written at
// node and has no elements, by the key by that is written as key. A type may have several
// methods of that signature, as the lookup of a node and that of its parent: then the one
// that is meant is known only where it has the usual name.
func (c *checker) lookupHelp(t types.Type, node int32, by operand, key string) []string {
	T := &c.info.Types
	help := []string{}
	for _, writes := range []bool{false, true} {
		lent := map[string]types.Type{}
		names := c.methodsLike(t, func(sel types.Selection, sig types.Type) bool {
			index, lends := T.Borrows(sig)
			if !lends || index >= 0 || (sel.Method.Mode == types.ModeInout) != writes || !c.takesKey(sig, by) {
				return false
			}
			lent[sel.Method.Name] = T.At(T.Results(sig), 0)
			return true
		})
		name, usual := "", pick(writes, "At", "Get")
		if len(names) == 1 {
			name = names[0]
		} else if _, has := lent[usual]; has {
			name = usual
		}
		if name == "" {
			continue
		}
		what := "the value"
		if held := lent[name]; !c.comesWithCb(t) {
			if T.Under(held) == types.KindOptional {
				held = T.Elem(T.Underlying(held))
			}
			what = c.a(held)
		}
		help = append(help, "`"+c.receiverText(node)+"."+name+"("+key+")` lends "+what+" "+pick(writes, "to change it", "to read it"))
	}
	return help
}

// removeHelp names the method that takes the value with a key out of one of type t, for
// `delete` with a value that is no map.
func (c *checker) removeHelp(t types.Type, node int32, by operand, key string) []string {
	for _, name := range c.methodsLike(t, func(sel types.Selection, sig types.Type) bool {
		return sel.Method.Mode == types.ModeInout && c.takesKey(sig, by)
	}) {
		if name == "Remove" || name == "Delete" {
			return []string{"`" + c.receiverText(node) + "." + name + "(" + key + ")` takes the value out"}
		}
	}
	return []string{}
}

// loopHelp names the methods that a loop over a value of type t ranges over, which is
// written at node and has no elements.
func (c *checker) loopHelp(t types.Type, node int32) []string {
	T := &c.info.Types
	text := c.receiverText(node)
	help := []string{}
	for _, name := range c.methodsLike(t, func(sel types.Selection, sig types.Type) bool {
		return sel.Method.Mode == types.ModeDefault && T.Count(sig) == 0 && T.Count(T.Results(sig)) == 1 && c.rangeable(T.Underlying(T.At(T.Results(sig), 0)))
	}) {
		if name == "All" {
			help = append(help, "`range "+text+".All()` lends each value to read it")
		}
	}
	if name := c.changingLoop(t); name != "" {
		help = append(help, "`range "+text+"."+name+"` lends each value to change it")
	}
	return help
}

// changingLoop returns the name of a method of t that a loop ranges over itself, and whose
// `yield` takes the last of its values with `inout`; it is empty where t has none, and where
// it has several. Only a parameter with the name `yield` says that the method is made for a
// loop: `RemoveIf(gone func(n inout Node) bool)` has the same type, and takes values out.
func (c *checker) changingLoop(t types.Type) string {
	T := &c.info.Types
	names := c.methodsLike(t, func(sel types.Selection, sig types.Type) bool {
		if sel.Method.Mode != types.ModeInout || !c.rangeable(sig) {
			return false
		}
		if params := c.info.Funcs[sel.Method.Func].Params; len(params) != 1 || c.info.Objects[params[0]].Name != "yield" {
			return false
		}
		y := T.Promising(T.Underlying(T.At(sig, 0)))
		return T.Count(y) > 0 && T.ParamMode(y, T.Count(y)-1) == types.ModeInout
	})
	if len(names) != 1 {
		return ""
	}
	return names[0]
}

// twin returns the other of two methods that lend the same place, one to read it and one to
// change it, as `Get` and `At` of an `arena.Arena` do: a method with the parameters and the
// result of the one that is called, and with a receiver that is lent to be written where
// writes is set. It is empty where there is none. does says what is known of it: that it lends
// the same place, for a type that comes with cb, and for any other what its signature says.
//
// Several methods may have that signature, as `FrontMut` and `BackMut` beside `Front` and
// `Back`. The one that is meant is then known only by a name that starts like the other one.
//
// node is the selector that names the method, or the call of it.
func (c *checker) twin(node int32, writes bool) (other string, does string) {
	T := &c.info.Types
	at := c.tree.Node(c.strip(node))
	if at.Kind == syntax.NodeCall {
		at = c.tree.Node(c.strip(at.A))
	}
	if at.Kind != syntax.NodeSelector {
		return "", ""
	}
	t := c.info.TypeOf[at.A]
	own := c.tree.Name(at.B)
	called := T.LookupFrom(t, own, c.at)
	if called.Kind != types.MethodSel || called.Method.Func < 0 {
		return "", ""
	}
	want := c.methodSig(called)
	if index, lends := T.Borrows(want); !lends || index >= 0 {
		return "", ""
	}
	names := c.methodsLike(t, func(sel types.Selection, sig types.Type) bool {
		// The two are told apart by whether what they lend can be written through.
		from, borrows := T.Borrows(sig)
		return borrows && from < 0 && T.Owning(sig) == T.Owning(want) && (T.Lends(sig)^T.Lends(want))&^types.LendsWrites == 0 && (sel.Method.Mode == types.ModeInout) == writes
	})
	if len(names) == 1 {
		other = names[0]
	}
	for _, name := range names {
		if len(names) > 1 && (strings.HasPrefix(name, own) || strings.HasPrefix(own, name)) {
			if other != "" {
				return "", ""
			}
			other = name
		}
	}
	return other, pick(c.comesWithCb(t), "lends the same place", "has the same parameters and the same result")
}

// taking has the words that the name of a method starts with which gives a value away, by the
// custom of Go and of the packages that come with cb. A method of the same signature with
// another name may do something else, as one that makes a new value for a key.
var taking = []string{"Remove", "Take", "Pop", "Delete", "remove", "take", "pop", "delete"}

// takenOutBy finds, for a value that a call of a method lends, the method that gives it away:
// `Remove` beside `Get` of an `arena.Arena`, which has the same parameters and the same
// result. root is what the value is reached from, and by the method that is called. Both are
// empty where there is none, where there are several, and where the receiver is one that
// cannot be changed there.
func (c *checker) takenOutBy(root int32) (name string, by string) {
	T := &c.info.Types
	for steps := 0; root != 0 && c.info.Objects[root].call == 0 && steps < len(c.info.Objects); steps++ {
		if o := c.info.Objects[root]; !o.Borrow && !o.Window {
			return "", ""
		}
		root = c.info.Objects[root].Source
	}
	if root == 0 || c.info.Objects[root].call == 0 {
		return "", ""
	}
	for from, steps := c.info.Objects[root].Source, 0; from != 0 && steps < len(c.info.Objects); from, steps = c.info.Objects[from].Source, steps+1 {
		if c.locked(from) {
			return "", ""
		}
	}
	at := c.tree.Node(c.strip(c.tree.Node(c.info.Objects[root].call).A))
	if at.Kind != syntax.NodeSelector {
		return "", ""
	}
	t := c.info.TypeOf[at.A]
	called := T.LookupFrom(t, c.tree.Name(at.B), c.at)
	if called.Kind != types.MethodSel || called.Method.Func < 0 {
		return "", ""
	}
	want := c.methodSig(called)
	names := c.methodsLike(t, func(sel types.Selection, sig types.Type) bool {
		if _, lends := T.Borrows(sig); lends || sel.Method.Mode != types.ModeInout || T.Count(sig) != T.Count(want) || T.Results(sig) != T.Results(want) {
			return false
		}
		for i := 0; i < T.Count(sig); i++ {
			if T.At(sig, i) != T.At(want, i) {
				return false
			}
		}
		for _, word := range taking {
			if strings.HasPrefix(sel.Method.Name, word) {
				return true
			}
		}
		return false
	})
	if len(names) != 1 {
		return "", ""
	}
	return names[0], c.tree.Name(at.B)
}
