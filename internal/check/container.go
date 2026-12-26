package check

import (
	"strings"

	"github.com/comeback-lang/comeback/internal/constant"
	"github.com/comeback-lang/comeback/internal/diag"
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
	if T.Points(t) {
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
	if T.Points(t) {
		t = T.Elem(T.Underlying(t))
	}
	pkg := T.Package(t)
	return pkg >= 0 && c.info.Packages[pkg].Held
}

// partOfCb reports whether a node stands in a file that comes with cb, which no message can
// ask the program to change.
func (c *checker) partOfCb(node int32) bool {
	if node == 0 {
		return false
	}
	file := int(c.fileOf(node))
	for _, p := range c.info.Packages {
		for _, f := range p.Files {
			if f == file {
				return p.Held
			}
		}
	}
	return false
}

// receiverText returns the text of a value as it stands in front of `.Method()`. A pointer
// is followed by the call itself, so `*p` becomes `p`.
func (c *checker) receiverText(node int32) string {
	n := c.tree.Node(node)
	switch {
	case n.Kind == syntax.NodeUnary && n.Op == syntax.Mul && c.info.Types.Points(c.info.TypeOf[c.strip(n.A)]):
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
			if !T.OfReceiver(sig) || (sel.Method.Mode == types.ModeInout) != writes || !c.takesKey(sig, by) {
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
	if !c.comesWithCb(t) {
		return help
	}
	if T.IsInteger(T.Default(by.typ)) {
		for _, line := range c.numberHelp(t, node, key) {
			help = append(help, line)
		}
		return help
	}
	v := c.freeName("v", "x", "value")
	for _, name := range c.methodsLike(t, func(sel types.Selection, sig types.Type) bool {
		return sel.Method.Mode == types.ModeInout && T.Count(sig) == 2 && T.ParamMode(sig, 1) == types.ModeSink && by.typ == T.At(sig, 0)
	}) {
		switch call := c.receiverText(node) + "." + name + "(" + key + ", " + v + ")"; name {
		case "Set":
			help = append(help, "`"+call+"` puts the value `"+v+"` there")
		case "AtOr":
			help = append(help, "`"+call+"` puts the value `"+v+"` there where there is none, and lends the value to change it")
		}
	}
	return help
}

// numberHelp says, for a number that stands where a slice has its index, how a value of type
// t is found, which a package that comes with cb declares: by the Ref or the Handle that was
// given for it. A Span has the Refs themselves.
func (c *checker) numberHelp(t types.Type, node int32, key string) []string {
	T := &c.info.Types
	text, by, lends := c.receiverText(node), types.Invalid, []string{}
	r := c.freeName("r", "ref", "at")
	for _, name := range c.methodsLike(t, func(sel types.Selection, sig types.Type) bool {
		if T.Count(sig) != 1 || T.IsInteger(T.At(sig, 0)) && sel.Method.Name != "Ref" || sel.Method.Name != "Get" && sel.Method.Name != "At" && sel.Method.Name != "Ref" {
			return false
		}
		if sel.Method.Name != "Ref" {
			by = T.At(sig, 0)
		}
		return true
	}) {
		switch name {
		case "Ref":
			return []string{"`" + text + ".Ref(" + key + ")` is the Ref of the value at that place, and `Items` of its Log lends the values as a slice"}
		case "Get":
			lends = append(lends, "`"+text+".Get("+r+")` lends it to read it")
		case "At":
			lends = append(lends, "`"+text+".At("+r+")` to change it")
		}
	}
	if len(lends) == 0 {
		return lends
	}
	return []string{"a value is found by its `" + c.typeName(by) + "`, which was given for it, and not by a number: " + strings.Join(lends, ", and ")}
}

// startedHelp says, for a count that is written into what a call may find nothing for, how
// the value gets a start: `uses.At(r)++` is `uses.AtOr(r, 0) += 1` where nothing is there yet.
func (c *checker) startedHelp(call int32, node int32) []string {
	T := &c.info.Types
	n := c.tree.Node(call)
	at := c.tree.Node(c.strip(n.A))
	if at.Kind != syntax.NodeSelector || c.tree.ListLen(n.B) != 1 || !c.comesWithCb(c.info.TypeOf[at.A]) {
		return []string{}
	}
	for _, name := range c.methodsLike(c.info.TypeOf[at.A], func(sel types.Selection, sig types.Type) bool {
		return sel.Method.Mode == types.ModeInout && T.Count(sig) == 2 && T.OfReceiver(sig)
	}) {
		if name == "AtOr" {
			v := c.freeName("v", "x", "value")
			start := c.receiverText(at.A) + ".AtOr(" + c.text(c.tree.ListAt(n.B, 0)) + ", " + v + ")"
			return []string{"to start with a value `" + v + "` where there is none yet, write `" + start + "` in place of `" + c.text(node) + "`: it lends the value that is there then"}
		}
	}
	return []string{}
}

// partHelp says, for a part `[a:b]` that is asked of a value of type t, which is written at
// node and is no slice, how a package that comes with cb lends several values at once, or how
// each of them is found.
func (c *checker) partHelp(t types.Type, node int32) []string {
	T := &c.info.Types
	if !c.comesWithCb(t) {
		return []string{}
	}
	of := types.Invalid
	if len(c.methodsLike(t, func(sel types.Selection, sig types.Type) bool {
		if sel.Method.Name != "Items" || T.Count(sig) != 1 {
			return false
		}
		of = T.At(sig, 0)
		return true
	})) > 0 {
		s := c.freeName("s", "span", "part")
		return []string{"`" + c.receiverText(node) + ".Items(" + s + ")` lends the values of `" + s + "`, " + c.a(of) + ", as a slice; `PushAll` gives the Span of the values that it adds"}
	}
	return c.numberHelp(t, node, c.freeName("i", "k", "at"))
}

// freeName returns the first of some names that the program does not use where it is
// checked, for a value that a message has to name.
func (c *checker) freeName(names ...string) string {
	for _, name := range names {
		if c.lookup(name) == 0 {
			return name
		}
	}
	return names[len(names)-1]
}

// growHelp names the method that adds the values args to one of type t, which is written at
// node and is no slice, for a call of `append`. spread is set for one slice followed by `...`.
// Of a method that the program declares nobody knows that it adds something.
func (c *checker) growHelp(t types.Type, node int32, args []int32, spread bool) []string {
	T := &c.info.Types
	if len(args) == 0 || spread && len(args) > 1 || !c.comesWithCb(t) {
		return []string{}
	}
	all := spread || len(args) > 1
	what := []string{}
	for _, arg := range args {
		what = append(what, c.text(arg))
	}
	for _, name := range c.methodsLike(t, func(sel types.Selection, sig types.Type) bool {
		return sel.Method.Mode == types.ModeInout && T.Count(sig) == 1 && T.ParamMode(sig, 0) == types.ModeSink
	}) {
		if name != "PushAll" && (all || name != "Push" && name != "Insert") || name == "PushAll" && !all {
			continue
		}
		given := strings.Join(what, ", ")
		if all && !spread {
			sel := T.LookupFrom(t, name, c.at)
			given = c.typeName(T.At(c.methodSig(sel), 0)) + "{" + given + "}"
		}
		if len(given) > 40 || strings.Contains(given, "\n") {
			given = pick(all, c.freeName("vs", "values"), c.freeName("v", "x", "value"))
		}
		return []string{"`" + c.receiverText(node) + "." + name + "(" + given + ")` adds the " + pick(all, "values", "value")}
	}
	return []string{}
}

// otherWord has the names under which other containers do what a method of a package that
// comes with cb does.
var otherWord = map[string][]string{
	"add":    {"Push", "Insert", "Set"},
	"append": {"Push", "Insert"},
	"insert": {"Push", "Set"},
	"push":   {"Insert"},
	"put":    {"Set", "Push", "Insert"},
	"delete": {"Remove"},
	"take":   {"Remove"},
	"reset":  {"Clear"},
	"size":   {"Len"},
	"length": {"Len"},
	"count":  {"Len"},
}

// calledOtherwise adds, to the message on a method name that a type which comes with cb does
// not have, the method that does what the name says. It reports whether it knows one. value is
// what the method is called on.
func (c *checker) calledOtherwise(d *diag.Diagnostic, at int32, t types.Type, name string, value int32) bool {
	if !c.comesWithCb(t) || !c.called(c.span(at)) {
		return false
	}
	asked := strings.ToLower(name)
	has := map[string]bool{}
	for _, one := range c.methodsLike(t, func(sel types.Selection, sig types.Type) bool { return true }) {
		has[one] = true
		if strings.ToLower(one) == asked {
			return false // the same word, with other capitals
		}
	}
	for _, one := range otherWord[asked] {
		if has[one] {
			d.Fixes = []diag.Fix{{Span: c.span(at), Replacement: one, Text: "that is what `" + one + "` does here"}}
			return true
		}
	}
	if c.onlyGrows(t) && (asked == "remove" || asked == "delete" || asked == "take" || asked == "pop") {
		d.Help = []string{c.staysHelp(t)}
		return true
	}
	if asked == "clear" || asked == "reset" {
		notes, help := c.clearHelp(t, value)
		d.Notes, d.Help = append(d.Notes, notes...), help
		return len(help) > 0
	}
	return false
}

// clearHelp says how a value of a type that comes with cb, which is written at node, is emptied:
// notes on why it cannot be where it stands, and what is written. It knows nothing to say of a
// value that no variable holds, and of one that is reached through a cursor, which only reads.
func (c *checker) clearHelp(t types.Type, node int32) ([]string, []string) {
	T := &c.info.Types
	if !c.comesWithCb(t) || c.rootOf(node) == 0 {
		return []string{}, []string{}
	}
	if T.Points(t) {
		t = T.Elem(T.Underlying(t))
	}
	node = c.strip(node)
	clears := len(c.methodsLike(t, func(sel types.Selection, sig types.Type) bool {
		return sel.Method.Name == "Clear" && sel.Method.Mode == types.ModeInout && T.Count(sig) == 0
	})) > 0
	if !clears && len(c.methodsLike(t, func(sel types.Selection, sig types.Type) bool {
		return sel.Method.Name == "At" && sel.Method.Mode == types.ModeInout
	})) == 0 {
		return []string{}, []string{}
	}
	by := c.sharedOn(node)
	if by == 0 && T.IsShared(c.info.TypeOf[node]) {
		by = node
	}
	if by != 0 {
		return c.sharedNotes(by)
	}
	for at := node; ; at = c.strip(c.tree.Node(at).A) {
		if _, _, cursor := c.cursorOf(c.info.TypeOf[at]); cursor {
			return []string{}, []string{}
		}
		if k := c.tree.Node(at).Kind; k != syntax.NodeSelector && k != syntax.NodeIndex && k != syntax.NodeUnary {
			break
		}
	}
	lead := ""
	if root := c.rootOf(node); c.sealed(root, node) {
		o := c.info.Objects[root]
		if !o.Param || o.Mode != types.ModeDefault || c.cut(node) != 0 {
			return []string{}, []string{}
		}
		lead = "where `" + o.Name + "` is declared `inout`, "
	}
	if clears {
		return []string{}, []string{lead + "`" + c.receiverText(node) + ".Clear()` takes every value out"}
	}
	text := c.text(node)
	if T.Points(c.info.TypeOf[node]) {
		text = "*" + c.enclose(node)
	}
	return []string{}, []string{lead + "a new one in its place is empty: `" + text + " = " + c.typeName(t) + "{}`"}
}

// onlyGrows reports whether t is an instance of `arena.Log`.
func (c *checker) onlyGrows(t types.Type) bool {
	return c.comesWithCb(t) && len(c.methodsLike(t, func(sel types.Selection, sig types.Type) bool { return sel.Method.Name == "PushAll" })) == 1
}

// staysHelp says what is written where the values of an `arena.Log` would be removed.
func (c *checker) staysHelp(t types.Type) string {
	T := &c.info.Types
	if T.Points(t) {
		t = T.Elem(T.Underlying(t))
	}
	return "the values of a Log stay until all of it goes; where they are removed one at a time, keep them in an `" + T.Packages()[T.Package(t)] + ".Arena`, which has `Remove`"
}

// lastIndex is the largest index of a value in an `arena.Log`.
const lastIndex = 1<<32 - 257

// refWanted adds, to the message on a number where an `arena.Ref` is asked for, how a Ref is
// made of an index.
func (c *checker) refWanted(d *diag.Diagnostic, node int32, target types.Type) bool {
	T := &c.info.Types
	if T.Kind(target) == types.KindOptional {
		target = T.Elem(target)
	}
	found := c.info.TypeOf[c.strip(node)]
	if !c.isRef(target) || found == types.Invalid || !T.IsInteger(T.Default(found)) {
		return false
	}
	pkg := T.Packages()[T.Package(target)]
	d.Notes = append(d.Notes, "`Push` gives the `"+pkg+".Ref` that finds a value, and a program keeps that: it says of which type the value is, which a number does not")
	if v := c.info.ValueOf[c.strip(node)]; v.Kind == constant.Integer && (v.I.Sign() < 0 || constant.Cmp(v.I, constant.FromUint64(lastIndex)) > 0) {
		return true // `RefFrom` would refuse this one
	}
	d.Help = append(d.Help, "for an index that was kept as a number, as in a file, `"+pkg+".RefFrom["+c.typeName(T.TypeArgs(target)[0])+"]("+pick(found == types.Uint32 || T.IsUntyped(found), c.text(node), "uint32("+c.text(node)+")")+")` makes the Ref again")
	return true
}

// isRef reports whether a type is an instance of `arena.Ref`.
func (c *checker) isRef(t types.Type) bool {
	T := &c.info.Types
	return c.comesWithCb(t) && T.Origin(t) != types.Invalid && T.Name(T.Origin(t)) == "Ref" && c.info.Packages[T.Package(t)].Path == "arena"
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
	if c.onlyGrows(t) {
		return []string{c.staysHelp(t)}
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
			help = append(help, c.allHelp(t, text))
		}
	}
	if name := c.changingLoop(t); name != "" {
		help = append(help, "`range "+text+"."+name+"` lends each value to change it")
	}
	if !c.comesWithCb(t) {
		return help
	}
	for _, name := range c.methodsLike(t, func(sel types.Selection, sig types.Type) bool {
		return sel.Method.Name == "Refs"
	}) {
		help = append(help, "`range "+text+"."+name+"()` gives the Ref of each value and borrows nothing, so the loop may call what changes the Log")
		if len(help) == 1 {
			help = append(help, "`Items` of the Log that gave the Span lends the values as a slice")
		}
	}
	return help
}

// allHelp says what a loop over the method `All` of a value of type t gives. text is the value.
func (c *checker) allHelp(t types.Type, text string) string {
	T := &c.info.Types
	if sel := T.LookupFrom(t, "All", c.at); sel.Kind == types.MethodSel && T.Count(T.Results(c.methodSig(sel))) == 1 {
		if of := T.Underlying(T.At(T.Results(c.methodSig(sel)), 0)); T.Kind(of) == types.KindFunc && T.Count(of) == 1 && T.Count(T.Underlying(T.At(of, 0))) == 2 {
			first := T.At(T.Underlying(T.At(of, 0)), 0)
			i, what := c.freeName("i", "at", "place"), "place"
			if !T.IsInteger(first) {
				i, what = c.freeName("r", "ref", "at"), "`"+c.typeName(first)+"`"
				if !c.isRef(first) {
					i = c.freeName("h", "handle", "at")
				}
			}
			return "`for " + i + ", " + c.freeName("v", "x", "value") + " := range " + text + ".All()` gives each " + what + ", and lends the value there to read it"
		}
	}
	return "`range " + text + ".All()` lends each value to read it"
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
	if !T.OfReceiver(want) {
		return "", ""
	}
	names := c.methodsLike(t, func(sel types.Selection, sig types.Type) bool {
		// The two are told apart by whether what they lend can be written through.
		return T.OfReceiver(sig) && T.Owning(sig) == T.Owning(want) && T.SameSources(sig, want) && (T.Lends(sig, 0)^T.Lends(want, 0))&^types.LendsWrites == 0 && (sel.Method.Mode == types.ModeInout) == writes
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
		if T.Borrows(sig) || sel.Method.Mode != types.ModeInout || T.Count(sig) != T.Count(want) || T.Results(sig) != T.Results(want) {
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
